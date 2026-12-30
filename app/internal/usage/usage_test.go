package usage

import (
	"errors"
	"os"
	"testing"
)

func TestParse(t *testing.T) {
	a, ok := claude([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"usage","response":{"subscription_type":"max","rate_limits":{"five_hour":null,"limits":[{"kind":"session","percent":12,"resets_at":null,"scope":null},{"kind":"weekly_all","percent":73,"resets_at":"2027-01-01T03:00:00+00:00","scope":null},{"kind":"weekly_scoped","percent":74,"resets_at":"2027-01-01T03:00:00+00:00","scope":{"model":{"display_name":"Fable"}}}]}}}}`))
	if !ok || a.Plan != "Max" || len(a.Limits) != 3 || a.Limits[0] != (Limit{"5 hours", 12, 0}) || a.Limits[1] != (Limit{"Week", 73, 1798772400000}) || a.Limits[2].Name != "Week, Fable" {
		t.Fatalf("%+v", a)
	}
	for _, l := range []string{`{"type":"control_response","response":{"request_id":"start"}}`, `{"type":"system"}`, `x`} {
		if _, ok := claude([]byte(l)); ok {
			t.Error(l)
		}
	}
	if a, ok := claude([]byte(`{"type":"control_response","response":{"subtype":"error","request_id":"usage","error":"unknown"}}`)); !ok || a.Error == "" {
		t.Error(a)
	}
	a, ok = codex([]byte(`{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":4,"windowDurationMins":300,"resetsAt":5},"secondary":{"usedPercent":1,"windowDurationMins":10080,"resetsAt":7},"planType":"pro"}}}`))
	if !ok || len(a.Limits) != 2 || a.Limits[0] != (Limit{"5 hours", 4, 5000}) || a.Limits[1].Name != "Week" {
		t.Fatalf("%+v", a)
	}
}

// LOCAL_USAGE=1 asks the programs on this computer.
func TestReadForReal(t *testing.T) {
	if os.Getenv("LOCAL_USAGE") == "" {
		t.Skip("LOCAL_USAGE=1")
	}
	for _, a := range Read(t.Context()) {
		t.Logf("%+v", a)
		if a.Error != "" {
			t.Error(a.Error)
		}
	}
}

func TestGrokSays(t *testing.T) {
	a := grokSays([]byte(`{"status":"ok","plan":"Ultra","period":"monthly","usedPercent":7.356,"resetsAt":"2027-01-24T21:08:08Z","partialFailure":null}`), "", nil)
	if a.Plan != "Ultra" || len(a.Limits) != 1 || a.Limits[0].Name != "Month" || a.Limits[0].Percent != 7 || a.Limits[0].Resets != 1800824888000 {
		t.Errorf("%+v", a)
	}
	if a := grokSays(nil, "Error: Not signed in. To authenticate without a browser, run:", errors.New("exit status 1")); !a.SignIn || a.Error != "" {
		t.Errorf("%+v", a)
	}
	if a := grokSays(nil, "Grok's background service can't report usage yet", errors.New("exit status 1")); a.SignIn || a.Error == "" {
		t.Errorf("%+v", a)
	}
	if a := grokSays(nil, "", nil); a.SignIn || a.Error == "" {
		t.Errorf("%+v", a)
	}
}
