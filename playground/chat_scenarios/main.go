package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
)

type Scenario struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	InitialData string   `json:"initial_data"`
	Turns       []string `json:"turns"`
	UserPrompt  string   `json:"user_prompt"`
	TTS         bool     `json:"tts"`
}

func main() {
	serverURL := flag.String("server", "http://localhost:3000", "URL base do servidor de chat")
	scenarioName := flag.String("scenario", "", "Nome do cenário (arquivo sem .json) ou caminho do JSON")
	runAll := flag.Bool("all", false, "Executa todos os cenários em examples/scenarios")
	scenariosDir := flag.String("dir", "examples/scenarios", "Diretório dos cenários")
	interactive := flag.Bool("interactive", false, "Após o roteiro, continua em modo interativo")
	showMeta := flag.Bool("meta", true, "Exibe latência/cache/rag/tools de cada resposta")
	flag.Parse()

	if !*runAll && strings.TrimSpace(*scenarioName) == "" {
		printUsageAndExit("informe -scenario ou use -all")
	}

	client := &http.Client{Timeout: 35 * time.Minute}
	chatURL := strings.TrimRight(*serverURL, "/") + "/chat"

	if *runAll {
		paths, err := listScenarioFiles(*scenariosDir)
		if err != nil {
			exitWithError(err)
		}
		for i, path := range paths {
			scenario, err := loadScenario(path)
			if err != nil {
				exitWithError(fmt.Errorf("falha em %s: %w", path, err))
			}
			if i > 0 {
				fmt.Println(strings.Repeat("=", 72))
			}
			if err := runScenario(client, chatURL, scenario, *interactive, *showMeta); err != nil {
				exitWithError(fmt.Errorf("erro no cenário %s: %w", scenario.Name, err))
			}
		}
		return
	}

	path := resolveScenarioPath(*scenarioName, *scenariosDir)
	scenario, err := loadScenario(path)
	if err != nil {
		exitWithError(err)
	}

	if err := runScenario(client, chatURL, scenario, *interactive, *showMeta); err != nil {
		exitWithError(err)
	}
}

func runScenario(client *http.Client, chatURL string, scenario *Scenario, interactive bool, showMeta bool) error {
	if scenario == nil {
		return errors.New("cenário inválido")
	}
	if strings.TrimSpace(scenario.InitialData) == "" {
		return errors.New("initial_data obrigatório no cenário")
	}

	fmt.Printf("\n[CENARIO] %s\n", scenario.Name)
	fmt.Printf("Descricao: %s\n", scenario.Description)
	fmt.Printf("Servidor: %s\n\n", chatURL)

	history := []models.HistoryItem{{Input: scenario.InitialData, Output: ""}}

	for _, turn := range scenario.Turns {
		turn = strings.TrimSpace(turn)
		if turn == "" {
			continue
		}
		resp, err := sendChat(client, chatURL, &models.ChatRequest{
			History:    history,
			Text:       turn,
			TTS:        scenario.TTS,
			UserPrompt: scenario.UserPrompt,
		})
		if err != nil {
			return err
		}

		printConversationTurn(turn, resp, showMeta)
		history = append(history, models.HistoryItem{Input: turn, Output: resp.Output})
	}

	if interactive {
		if err := interactiveLoop(client, chatURL, scenario, history, showMeta); err != nil {
			return err
		}
	}

	return nil
}

func interactiveLoop(client *http.Client, chatURL string, scenario *Scenario, history []models.HistoryItem, showMeta bool) error {
	fmt.Println("\n[INTERATIVO] Digite sua mensagem. Use /exit para sair.")
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("User: ")
		input, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("erro lendo input: %w", err)
		}
		if errors.Is(err, io.EOF) && strings.TrimSpace(input) == "" {
			fmt.Println()
			return nil
		}

		input = strings.TrimSpace(input)
		if input == "" {
			continue
		}
		if input == "/exit" {
			return nil
		}

		resp, err := sendChat(client, chatURL, &models.ChatRequest{
			History:    history,
			Text:       input,
			TTS:        scenario.TTS,
			UserPrompt: scenario.UserPrompt,
		})
		if err != nil {
			return err
		}

		printConversationTurn(input, resp, showMeta)
		history = append(history, models.HistoryItem{Input: input, Output: resp.Output})
	}
}

func sendChat(client *http.Client, chatURL string, req *models.ChatRequest) (*models.ChatResponse, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("erro serializando request: %w", err)
	}

	httpReq, err := http.NewRequest(http.MethodPost, chatURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("erro criando request HTTP: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("erro chamando /chat: %w", err)
	}
	defer httpResp.Body.Close()

	body, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, fmt.Errorf("erro lendo resposta: %w", err)
	}

	var chatResp models.ChatResponse
	if err := json.Unmarshal(body, &chatResp); err != nil {
		return nil, fmt.Errorf("erro parseando resposta (%d): %s", httpResp.StatusCode, string(body))
	}

	if httpResp.StatusCode >= 400 {
		if chatResp.Error != nil {
			return nil, fmt.Errorf("erro HTTP %d: %s", httpResp.StatusCode, *chatResp.Error)
		}
		return nil, fmt.Errorf("erro HTTP %d: %s", httpResp.StatusCode, strings.TrimSpace(string(body)))
	}

	return &chatResp, nil
}

func printConversationTurn(userText string, resp *models.ChatResponse, showMeta bool) {
	fmt.Printf("User: %s\n", userText)
	fmt.Printf("Agente: %s\n", strings.TrimSpace(resp.Output))
	if showMeta {
		fmt.Printf("[meta] latency=%dms cache_hit=%v rag_used=%v tools=%d\n", resp.Latency, resp.CacheHit, resp.RAGUsed, len(resp.ToolCalls))
	}
	fmt.Println()
}

func resolveScenarioPath(scenarioArg string, dir string) string {
	scenarioArg = strings.TrimSpace(scenarioArg)
	if strings.HasSuffix(scenarioArg, ".json") || strings.Contains(scenarioArg, "/") {
		return scenarioArg
	}
	return filepath.Join(dir, scenarioArg+".json")
}

func listScenarioFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("erro lendo diretório de cenários: %w", err)
	}

	files := make([]string, 0)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(strings.ToLower(name), ".json") {
			files = append(files, filepath.Join(dir, name))
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("nenhum cenário .json encontrado em %s", dir)
	}
	return files, nil
}

func loadScenario(path string) (*Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("erro lendo cenário %s: %w", path, err)
	}

	var s Scenario
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("erro parseando JSON do cenário %s: %w", path, err)
	}

	if strings.TrimSpace(s.Name) == "" {
		s.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}

	if len(s.Turns) == 0 {
		return nil, fmt.Errorf("cenário %s sem turns", s.Name)
	}
	return &s, nil
}

func printUsageAndExit(msg string) {
	if msg != "" {
		_, _ = fmt.Fprintf(os.Stderr, "erro: %s\n\n", msg)
	}
	_, _ = fmt.Fprintf(os.Stderr, "Uso:\n")
	_, _ = fmt.Fprintf(os.Stderr, "  go run ./playground/chat_scenarios -scenario boleto\n")
	_, _ = fmt.Fprintf(os.Stderr, "  go run ./playground/chat_scenarios -all\n")
	os.Exit(2)
}

func exitWithError(err error) {
	_, _ = fmt.Fprintf(os.Stderr, "erro: %v\n", err)
	os.Exit(1)
}
