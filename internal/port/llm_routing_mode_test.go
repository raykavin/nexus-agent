package port

import "testing"

func TestLLMRoutingModeHelpersAndValidation(t *testing.T) {
	tests := []struct {
		name         string
		mode         LLMRoutingMode
		wantBoth     bool
		wantSessions bool
		wantTimeout  bool
		wantValid    bool
	}{
		{
			name:      "both",
			mode:      LLMRoutingModeBoth,
			wantBoth:  true,
			wantValid: true,
		},
		{
			name:         "sessions",
			mode:         LLMRoutingModeSessions,
			wantSessions: true,
			wantValid:    true,
		},
		{
			name:        "timeout",
			mode:        LLMRoutingModeTimeout,
			wantTimeout: true,
			wantValid:   true,
		},
		{
			name: "invalid",
			mode: LLMRoutingMode("custom"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.mode.IsBoth(); got != tt.wantBoth {
				t.Fatalf("IsBoth() = %v, want %v", got, tt.wantBoth)
			}
			if got := tt.mode.IsSessions(); got != tt.wantSessions {
				t.Fatalf("IsSessions() = %v, want %v", got, tt.wantSessions)
			}
			if got := tt.mode.IsTimeout(); got != tt.wantTimeout {
				t.Fatalf("IsTimeout() = %v, want %v", got, tt.wantTimeout)
			}
			if got := tt.mode.IsValid(); got != tt.wantValid {
				t.Fatalf("IsValid() = %v, want %v", got, tt.wantValid)
			}
		})
	}
}
