package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// workerPoolSize is the number of persistent Python worker processes kept alive.
// Defaults to the number of logical CPUs, capped at 8.
var workerPoolSize = func() int {
	n := runtime.NumCPU()
	if n > 8 {
		return 8
	}
	if n < 1 {
		return 1
	}
	return n
}()

// workerRequest is a single tool invocation sent to a pool worker.
type workerRequest struct {
	ID     string `json:"id"`
	Script string `json:"script"`
	CWD    string `json:"cwd"`
	Input  string `json:"input"`
}

// workerResponse is the JSON-Line response returned by the worker process.
type workerResponse struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// poolWorker wraps a single persistent Python subprocess.
type poolWorker struct {
	cmd        *exec.Cmd
	stdin      *json.Encoder
	stdout     *bufio.Scanner
	stdoutPipe io.ReadCloser // kept to allow closing it, which unblocks Scanner.Scan
	mu         sync.Mutex   // serialises one call at a time per worker
	alive      atomic.Bool
}

func newPoolWorker(pythonBin, workerScript, rootDir string) (*poolWorker, error) {
	cmd := exec.Command(pythonBin, workerScript)
	cmd.Dir = rootDir
	cmd.Env = buildPythonEnv(rootDir, rootDir)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("pool worker stdin pipe: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("pool worker stdout pipe: %w", err)
	}
	cmd.Stderr = os.Stderr // forward Python tracebacks to the Go process log

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("pool worker start: %w", err)
	}

	pw := &poolWorker{
		cmd:        cmd,
		stdin:      json.NewEncoder(stdinPipe),
		stdout:     bufio.NewScanner(stdoutPipe),
		stdoutPipe: stdoutPipe,
	}
	pw.alive.Store(true)
	return pw, nil
}

// call sends a request to the worker and reads the response.
// It is safe for concurrent use , each call acquires the worker mutex.
func (pw *poolWorker) call(ctx context.Context, req workerRequest) (workerResponse, error) {
	if !pw.alive.Load() {
		return workerResponse{}, errors.New("worker process is not alive")
	}

	pw.mu.Lock()
	defer pw.mu.Unlock()

	if err := pw.stdin.Encode(req); err != nil {
		pw.alive.Store(false)
		return workerResponse{}, fmt.Errorf("writing to worker stdin: %w", err)
	}

	// Read response with context deadline awareness using a channel.
	type scanResult struct {
		line string
		err  error
	}
	ch := make(chan scanResult, 1)
	go func() {
		if pw.stdout.Scan() {
			ch <- scanResult{line: pw.stdout.Text()}
		} else {
			scanErr := pw.stdout.Err()
			if scanErr == nil {
				scanErr = errors.New("worker process closed stdout (EOF)")
			}
			pw.alive.Store(false)
			ch <- scanResult{err: scanErr}
		}
	}()

	select {
	case <-ctx.Done():
		// Close the stdout pipe so the blocked Scanner.Scan goroutine returns
		// immediately with EOF instead of leaking until the process exits.
		pw.alive.Store(false)
		_ = pw.stdoutPipe.Close()
		return workerResponse{}, ctx.Err()
	case res := <-ch:
		if res.err != nil {
			return workerResponse{}, res.err
		}
		var resp workerResponse
		if err := json.Unmarshal([]byte(res.line), &resp); err != nil {
			return workerResponse{}, fmt.Errorf("decoding worker response: %w", err)
		}
		return resp, nil
	}
}

func (pw *poolWorker) stop() {
	pw.alive.Store(false)
	// Close the pipe first so any goroutine blocked in Scanner.Scan unblocks.
	if pw.stdoutPipe != nil {
		_ = pw.stdoutPipe.Close()
	}
	if pw.cmd != nil && pw.cmd.Process != nil {
		_ = pw.cmd.Process.Kill()
		_ = pw.cmd.Wait()
	}
}

// ProcessPool maintains a fixed set of persistent Python worker processes and
// distributes tool invocations across them via a round-robin channel.
type ProcessPool struct {
	workers    []*poolWorker
	workCh     chan *poolWorker
	stopOnce   sync.Once
	workerFile string
}

// newProcessPool starts N Python worker processes reading from the shared
// worker script. It returns an error if the worker script or Python binary
// cannot be found, or if any worker process fails to start.
func newProcessPool(pythonBin, rootDir string) (*ProcessPool, error) {
	workerScript := filepath.Join(rootDir, "_pool_worker.py")
	if _, err := os.Stat(workerScript); err != nil {
		return nil, fmt.Errorf("pool worker script not found at %s: %w", workerScript, err)
	}

	pool := &ProcessPool{
		workers:    make([]*poolWorker, 0, workerPoolSize),
		workCh:     make(chan *poolWorker, workerPoolSize),
		workerFile: workerScript,
	}

	for i := 0; i < workerPoolSize; i++ {
		w, err := newPoolWorker(pythonBin, workerScript, rootDir)
		if err != nil {
			pool.Shutdown()
			return nil, fmt.Errorf("starting pool worker %d: %w", i, err)
		}
		pool.workers = append(pool.workers, w)
		pool.workCh <- w
	}

	return pool, nil
}

// Run executes a tool script via a pool worker. It acquires an idle worker,
// sends the request, and returns the output string. If the worker is dead it
// is replaced transparently before retrying once.
func (p *ProcessPool) Run(ctx context.Context, script, cwd, input, pythonBin, rootDir string) (string, error) {
	reqID := fmt.Sprintf("%d", time.Now().UnixNano())

	// Acquire a worker from the pool.
	var w *poolWorker
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case w = <-p.workCh:
	}

	// Always return the worker (possibly replaced) to the pool.
	defer func() { p.workCh <- w }()

	// If the worker died, attempt one replacement.
	if !w.alive.Load() {
		w.stop()
		fresh, err := newPoolWorker(pythonBin, p.workerFile, rootDir)
		if err != nil {
			return "", fmt.Errorf("replacing dead pool worker: %w", err)
		}
		w = fresh
	}

	req := workerRequest{
		ID:     reqID,
		Script: script,
		CWD:    cwd,
		Input:  input,
	}

	resp, err := w.call(ctx, req)
	if err != nil {
		// Mark dead and let the deferred return put it back , it will be replaced next time.
		w.alive.Store(false)
		return "", fmt.Errorf("worker call failed: %w", err)
	}
	if !resp.OK {
		return "", fmt.Errorf("tool error: %s", resp.Error)
	}
	return resp.Output, nil
}

// Shutdown terminates all worker processes.
func (p *ProcessPool) Shutdown() {
	p.stopOnce.Do(func() {
		for _, w := range p.workers {
			w.stop()
		}
	})
}

// global pool singleton, initialised lazily on first use.
var (
	globalPool     *ProcessPool
	globalPoolOnce sync.Once
	globalPoolErr  error
)

// getOrCreatePool returns the shared ProcessPool, creating it on first call.
// If the pool worker script is not found (older deployment without the file)
// it returns nil, nil , callers fall back to the legacy per-call subprocess.
func getOrCreatePool(pythonBin, rootDir string) (*ProcessPool, error) {
	globalPoolOnce.Do(func() {
		globalPool, globalPoolErr = newProcessPool(pythonBin, rootDir)
	})
	return globalPool, globalPoolErr
}

// ShutdownGlobalPool terminates the global Python worker pool if it was
// initialised. Safe to call even if the pool was never created.
func ShutdownGlobalPool() {
	if globalPool != nil {
		globalPool.Shutdown()
	}
}
