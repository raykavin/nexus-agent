package port

// ToolRuntime identifies the execution environment for a toolpack.
// Registering a new runtime here (and implementing it in the tools package)
// is the only change required to add support for a language other than Python.
type ToolRuntime string

const (
	// ToolRuntimePython is the Python subprocess-based runtime.
	ToolRuntimePython ToolRuntime = "python"
)

// SupportedToolRuntimes is the authoritative registry of known runtimes.
// Manifest validation checks against this set so that new runtimes are
// accepted without modifying the validation logic.
var SupportedToolRuntimes = map[ToolRuntime]struct{}{
	ToolRuntimePython: {},
}
