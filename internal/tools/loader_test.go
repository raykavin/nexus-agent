package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"
)

type mockLogger struct{}

func newMockLogger() port.Logger { return &mockLogger{} }

func (l *mockLogger) WithField(_ string, _ any) port.Logger { return l }

func (l *mockLogger) WithFields(_ map[string]any) port.Logger { return l }

func (l *mockLogger) WithError(_ error) port.Logger { return l }

func (l *mockLogger) Print(_ ...any) {}

func (l *mockLogger) Debug(_ ...any) {}

func (l *mockLogger) Info(_ ...any) {}

func (l *mockLogger) Warn(_ ...any) {}

func (l *mockLogger) Error(_ ...any) {}

func (l *mockLogger) Fatal(_ ...any) {}

func (l *mockLogger) Panic(_ ...any) {}

func (l *mockLogger) Printf(_ string, _ ...any) {}

func (l *mockLogger) Debugf(_ string, _ ...any) {}

func (l *mockLogger) Infof(_ string, _ ...any) {}

func (l *mockLogger) Warnf(_ string, _ ...any) {}

func (l *mockLogger) Errorf(_ string, _ ...any) {}

func (l *mockLogger) Fatalf(_ string, _ ...any) {}

func (l *mockLogger) Panicf(_ string, _ ...any) {}

type toolsConfigStub struct {
	dir string
}

var _ port.ToolsConfigProvider = (*toolsConfigStub)(nil)

func (c toolsConfigStub) GetToolpacksDir() string { return c.dir }

func repoRelativeToolpacksDir() string {
	return filepath.Join("..", "..", "toolpacks")
}

func loadRepoDefinitions(t *testing.T) ([]agent.Definition, agent.CacheTTLPolicy) {
	t.Helper()

	defs, policy, err := LoadDefinitions(context.Background(), toolsConfigStub{
		dir: repoRelativeToolpacksDir(),
	}, newMockLogger())
	if err != nil {
		t.Fatalf("LoadDefinitions() error: %v", err)
	}
	return defs, policy
}

func toolByName(t *testing.T, defs []agent.Definition, name string) *agent.Definition {
	t.Helper()
	for _, def := range defs {
		if def.Tool.Name() == name {
			copy := def
			return &copy
		}
	}
	t.Fatalf("tool not found: %s", name)
	return nil
}

func parseJSONMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("invalid JSON output: %v raw=%q", err, raw)
	}
	return out
}

func TestLoadDefinitions_LoadsRepoToolpacksAndPolicies(t *testing.T) {
	defs, policy := loadRepoDefinitions(t)
	if len(defs) != 19 {
		t.Fatalf("LoadDefinitions() len = %d, want 19", len(defs))
	}

	seen := make(map[string]bool, len(defs))
	for _, def := range defs {
		if def.Tool.Name() == "" {
			t.Fatal("tool name must not be empty")
		}
		if seen[def.Tool.Name()] {
			t.Fatalf("duplicate tool name: %s", def.Tool.Name())
		}
		seen[def.Tool.Name()] = true
		if def.Description == "" {
			t.Fatalf("tool %s must have description", def.Tool.Name())
		}
		if def.Schema.Type != "object" {
			t.Fatalf("tool %s must have object schema, got %q", def.Tool.Name(), def.Schema.Type)
		}
	}

	if _, ok := policy.ShortTools["orders_checkout"]; !ok {
		t.Fatalf("expected orders_checkout in short TTL policy")
	}
	if _, ok := policy.ShortTools["get_weather_forecast"]; !ok {
		t.Fatalf("expected get_weather_forecast in short TTL policy")
	}
	if _, ok := policy.ShortTools["donate"]; !ok {
		t.Fatalf("expected donate in short TTL policy")
	}
	if _, ok := policy.ShortTools["title_settle_and_unblock"]; !ok {
		t.Fatalf("expected title_settle_and_unblock in short TTL policy")
	}
	if _, ok := policy.MediumTools["get_client"]; !ok {
		t.Fatalf("expected get_client in medium TTL policy")
	}
}

func TestLoadDefinitions_NoToolManifestsFound(t *testing.T) {
	emptyDir := t.TempDir()
	_, _, err := LoadDefinitions(context.Background(), toolsConfigStub{dir: emptyDir}, newMockLogger())
	if err == nil || !strings.Contains(err.Error(), "no tool manifests found") {
		t.Fatalf("expected no manifests error, got: %v", err)
	}
}

func TestOrdersCheckoutTool_AppendsRecord(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "orders_checkout")

	filePath := filepath.Join(t.TempDir(), "orders_checkout.txt")
	t.Setenv("ORDERS_CHECKOUT_FILE", filePath)

	out, err := def.Tool.Call(context.Background(), `{"nome":"Ana","pedido":"1 pizza margherita, 1 refrigerante lata"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}

	payload := parseJSONMap(t, out)
	if payload["name"] != "orders_checkout" {
		t.Fatalf("unexpected tool name: %+v", payload)
	}

	output, ok := payload["output"].(map[string]any)
	if !ok {
		t.Fatalf("expected output object, got: %T", payload["output"])
	}
	if output["success"] != true {
		t.Fatalf("expected success=true, got: %v", output["success"])
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	text := string(content)
	for _, expected := range []string{
		"NOME: Ana",
		"PEDIDO: 1 pizza margherita, 1 refrigerante lata",
		"DATA/HORA:",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("expected record to contain %q, got: %s", expected, text)
		}
	}
}

func TestGetWeatherForecastTool_AppendsRequestRecord(t *testing.T) {
	viaCEPSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Path; got != "/ws/66015000/json/" {
			t.Fatalf("unexpected viacep path: %q", got)
		}
		_, _ = io.WriteString(w, `{"localidade":"Belém","uf":"PA"}`)
	}))
	defer viaCEPSrv.Close()

	geocodeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if got := query.Get("name"); got != "Belém" {
			t.Fatalf("unexpected geocoding name: %q", got)
		}
		if got := query.Get("countryCode"); got != "BR" {
			t.Fatalf("unexpected countryCode: %q", got)
		}
		_, _ = io.WriteString(w, `{
			"results":[
				{
					"name":"Belém",
					"admin1":"Pará",
					"country":"Brasil",
					"country_code":"BR",
					"latitude":-1.45583,
					"longitude":-48.50444
				}
			]
		}`)
	}))
	defer geocodeSrv.Close()

	forecastSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if got := query.Get("latitude"); got != "-1.45583" {
			t.Fatalf("unexpected latitude: %q", got)
		}
		if got := query.Get("longitude"); got != "-48.50444" {
			t.Fatalf("unexpected longitude: %q", got)
		}
		if got := query.Get("forecast_days"); got != "4" {
			t.Fatalf("unexpected forecast_days: %q", got)
		}
		_, _ = io.WriteString(w, `{
			"timezone":"America/Belem",
			"current":{
				"temperature_2m":26.1,
				"apparent_temperature":29.4,
				"relative_humidity_2m":85,
				"precipitation":0.2,
				"weather_code":2,
				"wind_speed_10m":8.5,
				"is_day":1
			},
			"daily":{
				"time":["2026-03-13","2026-03-14","2026-03-15","2026-03-16"],
				"weather_code":[2,61,3,80],
				"temperature_2m_max":[30.1,29.0,28.4,29.3],
				"temperature_2m_min":[24.2,24.0,23.8,24.1],
				"precipitation_probability_max":[35,70,40,65],
				"precipitation_sum":[0.2,8.4,0.0,2.1],
				"wind_speed_10m_max":[10.5,12.0,9.2,11.4]
			}
		}`)
	}))
	defer forecastSrv.Close()

	logFilePath := filepath.Join(t.TempDir(), "weather_requests.txt")
	t.Setenv("WEATHER_REQUESTS_FILE", logFilePath)
	t.Setenv("WEATHER_CEP_URL", viaCEPSrv.URL+"/ws/{cep}/json/")
	t.Setenv("WEATHER_GEOCODING_URL", geocodeSrv.URL)
	t.Setenv("WEATHER_FORECAST_URL", forecastSrv.URL)

	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "get_weather_forecast")

	out, err := def.Tool.Call(context.Background(), `{"location":"66015000","forecast_days":4,"user_identifier":"Ana - protocolo ABC123"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}

	payload := parseJSONMap(t, out)
	if payload["name"] != "get_weather_forecast" {
		t.Fatalf("unexpected tool name: %+v", payload)
	}

	output, ok := payload["output"].(map[string]any)
	if !ok {
		t.Fatalf("expected output object, got: %T", payload["output"])
	}
	if output["user_identifier"] != "Ana - protocolo ABC123" {
		t.Fatalf("unexpected user_identifier: %+v", output["user_identifier"])
	}

	resolvedLocation, ok := output["resolved_location"].(map[string]any)
	if !ok {
		t.Fatalf("expected resolved_location object, got: %T", output["resolved_location"])
	}
	if resolvedLocation["label"] != "Belém/PA" {
		t.Fatalf("unexpected resolved location: %+v", resolvedLocation)
	}

	content, err := os.ReadFile(logFilePath)
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	text := string(content)
	for _, expected := range []string{
		"USER_IDENTIFIER: Ana - protocolo ABC123",
		"REQUESTED_LOCATION: 66015000",
		"RESOLVED_LOCATION: Belém/PA",
		"FORECAST_DAYS: 4",
		"DATA/HORA:",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("expected weather request log to contain %q, got: %s", expected, text)
		}
	}
}

func TestDonateTool_CreatesPixAndAppendsRequestRecord(t *testing.T) {
	pixSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Method; got != http.MethodPost {
			t.Fatalf("unexpected method: %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-api-key" {
			t.Fatalf("unexpected authorization header: %q", got)
		}

		var requestBody map[string]any
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Fatalf("Decode() error: %v", err)
		}
		if got := requestBody["amount"]; got != float64(1234) {
			t.Fatalf("unexpected amount: %#v", got)
		}
		if got := requestBody["expiresIn"]; got != float64(5400) {
			t.Fatalf("unexpected expiresIn: %#v", got)
		}

		metadata, ok := requestBody["metadata"].(map[string]any)
		if !ok {
			t.Fatalf("expected metadata object, got: %T", requestBody["metadata"])
		}
		if metadata["user_identifier"] != "Ana - protocolo ABC123" {
			t.Fatalf("unexpected user_identifier metadata: %#v", metadata["user_identifier"])
		}
		if metadata["donor_name"] != "Ana" {
			t.Fatalf("unexpected donor_name metadata: %#v", metadata["donor_name"])
		}

		_, _ = io.WriteString(w, `{
			"error": null,
			"data": {
				"id": "pix_123",
				"amount": 1234,
				"status": "PENDING",
				"brCode": "00020101021226880014br.gov.bcb.pix2566pix.example.com/pay",
				"brCodeBase64": "cGl4LWJhc2U2NA==",
				"expiresAt": "2026-03-14T18:00:00.000Z",
				"createdAt": "2026-03-14T17:00:00.000Z",
				"updatedAt": "2026-03-14T17:00:00.000Z",
				"platformFee": 0,
				"devMode": false
			}
		}`)
	}))
	defer pixSrv.Close()

	logFilePath := filepath.Join(t.TempDir(), "donate_requests.txt")
	t.Setenv("ABACATEPAY_API_KEY", "test-api-key")
	t.Setenv("ABACATEPAY_PIX_QRCODE_URL", pixSrv.URL)
	t.Setenv("ABACATEPAY_PIX_EXPIRES_IN", "5400")
	t.Setenv("DONATE_REQUESTS_FILE", logFilePath)

	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "donate")

	out, err := def.Tool.Call(context.Background(), `{"amount":"R$ 12,34","user_identifier":"Ana - protocolo ABC123","donor_name":"Ana"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}

	payload := parseJSONMap(t, out)
	if payload["name"] != "donate" {
		t.Fatalf("unexpected tool name: %+v", payload)
	}

	output, ok := payload["output"].(map[string]any)
	if !ok {
		t.Fatalf("expected output object, got: %T", payload["output"])
	}
	if output["success"] != true {
		t.Fatalf("expected success=true, got: %v", output["success"])
	}
	if output["amount_brl"] != "R$ 12,34" {
		t.Fatalf("unexpected amount_brl: %#v", output["amount_brl"])
	}
	if output["pix_id"] != "pix_123" {
		t.Fatalf("unexpected pix_id: %#v", output["pix_id"])
	}

	content, err := os.ReadFile(logFilePath)
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	text := string(content)
	for _, expected := range []string{
		"USER_IDENTIFIER: Ana - protocolo ABC123",
		"DONOR_NAME: Ana",
		"AMOUNT_BRL: R$ 12,34",
		"AMOUNT_CENTS: 1234",
		"PIX_ID: pix_123",
		"STATUS: PENDING",
		"DATA/HORA:",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("expected donate request log to contain %q, got: %s", expected, text)
		}
	}
}

func TestTransferTool_InvalidTargetReturnsStructuredFailure(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "transfer")

	out, err := def.Tool.Call(context.Background(), `{"reason":"r","message":"m","target":"invalid","priority_level":"N1","city":"Marabá","contract_id":"123","cpf_cnpj":"52998224725"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["success"] != false {
		t.Fatalf("expected success=false, got: %v", payload["success"])
	}
}

func TestCPFCNPJValidatorTool_ValidCPF(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "cpf_cnpj_validator")

	out, err := def.Tool.Call(context.Background(), `{"cpf_cnpj":"52998224725"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["valid"] != true || payload["type"] != "cpf" {
		t.Fatalf("unexpected validator output: %+v", payload)
	}
}

func TestGetApplicationInformationTool_UnsupportedApp(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "get_application_information")

	out, err := def.Tool.Call(context.Background(), `{"app":"spotify"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["success"] != false {
		t.Fatalf("expected success=false, got: %v", payload["success"])
	}
}

func TestValidateVerificationCodeTool_InvalidCode(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "validate_verification_code")

	out, err := def.Tool.Call(context.Background(), `{"code":"123456"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["valid"] != false {
		t.Fatalf("expected valid=false, got: %v", payload["valid"])
	}
}

func TestTitleSettleAndUnblockTool_SettledAndUnblocked(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "title_settle_and_unblock")

	out, err := def.Tool.Call(context.Background(), `{
		"amount":"R$ 5,00",
		"payment_date":"2026-03-03T10:30:00-03:00",
		"beneficiary_name":"Jose Wilson Guedes Feitosa",
		"payer_name":"Raykavin Penha Meireles",
		"bank":"Banco XPTO",
		"transaction_id":"E2E123"
	}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}

	payload := parseJSONMap(t, out)
	if payload["status"] != "settled_and_unblocked" {
		t.Fatalf("expected settled_and_unblocked, got: %v", payload["status"])
	}
	received, ok := payload["received_data"].(map[string]any)
	if !ok {
		t.Fatalf("expected received_data object, got: %T", payload["received_data"])
	}
	if amount, ok := received["amount"].(float64); !ok || amount != 5.0 {
		t.Fatalf("expected normalized amount 5.0, got: %#v", received["amount"])
	}
}

func TestTitleSettleAndUnblockTool_PendingReviewWithPartialData(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "title_settle_and_unblock")

	out, err := def.Tool.Call(context.Background(), `{
		"amount": 99.9,
		"payment_date": "2026-03-04T08:00:00Z",
		"beneficiary_name": null,
		"payer_name": null,
		"bank": "Banco Y"
	}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["status"] != "pending_review" {
		t.Fatalf("expected pending_review, got: %v", payload["status"])
	}
}

func TestTitleSettleAndUnblockTool_PendingReviewWhenRuleDoesNotMatch(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "title_settle_and_unblock")

	out, err := def.Tool.Call(context.Background(), `{
		"amount":"R$ 5,00",
		"payment_date":"2026-03-04T08:00:00Z",
		"beneficiary_name":"Outro Beneficiario",
		"payer_name":"Raykavin Penha Meireles",
		"bank":"Banco Y",
		"transaction_id":"ABC"
	}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["status"] != "pending_review" {
		t.Fatalf("expected pending_review, got: %v", payload["status"])
	}
}

func TestTitleSettleAndUnblockTool_FailedWhenNoData(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "title_settle_and_unblock")

	out, err := def.Tool.Call(context.Background(), `{}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["status"] != "failed" {
		t.Fatalf("expected failed, got: %v", payload["status"])
	}
}

func TestLocalToolpacksHappyPathSuite(t *testing.T) {
	defs, _ := loadRepoDefinitions(t)

	cases := []struct {
		name  string
		input string
		check func(t *testing.T, payload map[string]any)
	}{
		{
			name:  "finish",
			input: `{"reason":"cliente encerrou","message":"Até mais"}`,
			check: func(t *testing.T, payload map[string]any) {
				if payload["action"] != "finish" {
					t.Fatalf("unexpected finish payload: %+v", payload)
				}
			},
		},
		{
			name:  "get_billets",
			input: `{"contract_id":"123"}`,
			check: func(t *testing.T, payload map[string]any) {
				if payload["contract_id"] != "123" {
					t.Fatalf("unexpected billets payload: %+v", payload)
				}
			},
		},
		{
			name:  "get_plans",
			input: `{"city":"Marabá","type":"residencial"}`,
			check: func(t *testing.T, payload map[string]any) {
				if payload["city"] != "Marabá" || payload["type"] != "residencial" {
					t.Fatalf("unexpected plans payload: %+v", payload)
				}
			},
		},
		{
			name:  "get_contract_applications",
			input: `{"contract_id":"123"}`,
			check: func(t *testing.T, payload map[string]any) {
				apps, ok := payload["applications"].([]any)
				if !ok || len(apps) == 0 {
					t.Fatalf("unexpected applications payload: %+v", payload)
				}
			},
		},
		{
			name:  "redeem_application",
			input: `{"cpf_cnpj":"52998224725","integrator_code":"DZR_001"}`,
			check: func(t *testing.T, payload map[string]any) {
				if payload["success"] != true {
					t.Fatalf("unexpected redeem payload: %+v", payload)
				}
			},
		},
		{
			name:  "get_application_status",
			input: `{"cpf_cnpj":"52998224725","integrator_code":"GBP_001"}`,
			check: func(t *testing.T, payload map[string]any) {
				if payload["status"] != "active" {
					t.Fatalf("unexpected application status payload: %+v", payload)
				}
			},
		},
		{
			name:  "emit_registration_update_code",
			input: `{"cpf_cnpj":"52998224725","platform":"email"}`,
			check: func(t *testing.T, payload map[string]any) {
				if payload["success"] != true || payload["platform"] != "email" {
					t.Fatalf("unexpected emit code payload: %+v", payload)
				}
			},
		},
		{
			name:  "registration_update",
			input: `{"cpf_cnpj":"52998224725","type":"email","data":"novo@email.com","contract_id":"123"}`,
			check: func(t *testing.T, payload map[string]any) {
				if payload["success"] != true || payload["updated_field"] != "email" {
					t.Fatalf("unexpected registration update payload: %+v", payload)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			def := toolByName(t, defs, tc.name)
			out, err := def.Tool.Call(context.Background(), tc.input)
			if err != nil {
				t.Fatalf("Call() error: %v", err)
			}
			tc.check(t, parseJSONMap(t, out))
		})
	}
}

func TestGetClientTool_UsesHTTPAndOAuth(t *testing.T) {
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("unexpected token method: %s", r.Method)
		}
		_ = r.ParseForm()
		if got := r.Form.Get("client_id"); got != "client-id" {
			t.Fatalf("unexpected client_id: %q", got)
		}
		_, _ = io.WriteString(w, `{"access_token":"token-123","token_type":"Bearer"}`)
	}))
	defer tokenSrv.Close()

	clientSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer token-123" {
			t.Fatalf("unexpected authorization header: %q", got)
		}
		if got := r.URL.Query().Get("tx_id"); got != "52998224725" {
			t.Fatalf("unexpected tx_id: %q", got)
		}
		_, _ = io.WriteString(w, `[{"id":"C1","name":"Cliente Teste"}]`)
	}))
	defer clientSrv.Close()

	t.Setenv("GET_CLIENT_ENDPOINT", clientSrv.URL)
	t.Setenv("GET_CLIENT_OAUTH2_ENDPOINT", tokenSrv.URL)
	t.Setenv("GET_CLIENT_OAUTH2_CLIENT_ID", "client-id")
	t.Setenv("GET_CLIENT_OAUTH2_CLIENT_SECRET", "client-secret")
	t.Setenv("GET_CLIENT_OAUTH2_GRANT_TYPE", "client_credentials")
	t.Setenv("GET_CLIENT_OAUTH2_SCOPE", "scope-a")

	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "get_client")

	out, err := def.Tool.Call(context.Background(), `{"cpf_cnpj":"529.982.247-25"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["name"] != "get_client" {
		t.Fatalf("unexpected payload: %+v", payload)
	}
}

func TestGetOccurrencesTool_PostsExpectedPayload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer occ-token" {
			t.Fatalf("unexpected authorization header: %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("invalid request body: %v body=%s", err, string(body))
		}
		if payload["clientTxID"] != "52998224725" || payload["notifyTypeIDs"] != "3" {
			t.Fatalf("unexpected request body: %v", payload)
		}
		_, _ = io.WriteString(w, `{"data":{"length":1,"notifications":[{"content":"Falha geral"}]}}`)
	}))
	defer srv.Close()

	t.Setenv("GET_OCCURRENCES_ENDPOINT", srv.URL)
	t.Setenv("GET_OCCURRENCES_AUTHORIZATION", "Bearer occ-token")

	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "get_occurrences")

	out, err := def.Tool.Call(context.Background(), `{"cpf_cnpj":"52998224725"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["name"] != "get_occurrences" {
		t.Fatalf("unexpected payload: %+v", payload)
	}
}

func TestUnblockContractTool_CompletesFlow(t *testing.T) {
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		_, _ = io.WriteString(w, `{"access_token":"check-token","token_type":"Bearer"}`)
	}))
	defer tokenSrv.Close()

	unblockCalled := false
	checkCalled := false

	unblockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unblockCalled = true
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"data_unblock_contract": "123"`) &&
			!strings.Contains(string(body), `"data_unblock_contract":"123"`) {
			t.Fatalf("unexpected unblock body: %s", string(body))
		}
		_, _ = io.WriteString(w, `{"contract_id":"123"}`)
	}))
	defer unblockSrv.Close()

	checkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkCalled = true
		if got := r.Header.Get("Authorization"); got != "Bearer check-token" {
			t.Fatalf("unexpected check auth header: %q", got)
		}
		if got := r.URL.Query().Get("contract_id"); got != "123" {
			t.Fatalf("unexpected contract_id query: %q", got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer checkSrv.Close()

	t.Setenv("UNBLOCK_CONTRACT_ENDPOINT", unblockSrv.URL)
	t.Setenv("UNBLOCK_CONTRACT_AUTHORIZATION", "raw-unblock-token")
	t.Setenv("UNBLOCK_CONTRACT_CHECK_ENDPOINT", checkSrv.URL)
	t.Setenv("UNBLOCK_CONTRACT_CHECK_OAUTH2_CLIENT_ID", "client-id")
	t.Setenv("UNBLOCK_CONTRACT_CHECK_OAUTH2_CLIENT_SECRET", "client-secret")
	t.Setenv("UNBLOCK_CONTRACT_CHECK_OAUTH2_GRANT_TYPE", "client_credentials")
	t.Setenv("UNBLOCK_CONTRACT_CHECK_OAUTH2_SCOPE", "scope-a")
	t.Setenv("UNBLOCK_CONTRACT_CHECK_OAUTH2_ENDPOINT", tokenSrv.URL)

	defs, _ := loadRepoDefinitions(t)
	def := toolByName(t, defs, "unblock_contract")

	out, err := def.Tool.Call(context.Background(), `{"contract_id":"123"}`)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}
	payload := parseJSONMap(t, out)
	if payload["success"] != true {
		t.Fatalf("unexpected unblock payload: %+v", payload)
	}
	if !unblockCalled || !checkCalled {
		t.Fatalf("expected unblock and check endpoints to be called")
	}
}
