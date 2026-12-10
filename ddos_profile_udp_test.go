package cubepath

import (
	"encoding/json"
	"testing"
)

func TestProfileRequestOmitsUDPSrcPPSWhenNil(t *testing.T) {
	b, err := json.Marshal(DefaultDDoSProtectionProfile())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["udp_src_pps"]; ok {
		t.Fatalf("udp_src_pps must not be sent when unset: %v", m)
	}

	zero := 0
	req := DefaultDDoSProtectionProfile()
	req.UDPSrcPPS = &zero
	b, _ = json.Marshal(req)
	m = map[string]interface{}{}
	_ = json.Unmarshal(b, &m)
	if v, ok := m["udp_src_pps"]; !ok || v != 0.0 {
		t.Fatalf("an explicit 0 (default) must be sent: %v", m)
	}
}

func TestProfileReadsUDPSrcPPS(t *testing.T) {
	var p DDoSProtectionProfile
	if err := json.Unmarshal([]byte(`{"udp_validation_level":1,"udp_src_pps":500,"udp_validation_level_2_allowed":true}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.UDPSrcPPS != 500 || !p.UDPValidationLevel2Allowed || p.UDPValidationLevel != 1 {
		t.Fatalf("got %+v", p)
	}
}
