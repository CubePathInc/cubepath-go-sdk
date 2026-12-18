package cubepath

import (
	"fmt"
	"strings"
	"testing"
)

func TestSigningSecretIsNotPrinted(t *testing.T) {
	c := &NotificationChannel{ID: "n1", Type: "signed_webhook", SigningSecret: "whsec_topsecret"}
	r := NotificationChannelSecretRotation{ID: "n1", SigningSecret: "whsec_topsecret"}
	for _, s := range []string{fmt.Sprintf("%v", c), fmt.Sprintf("%+v", *c), fmt.Sprintf("%#v", c), fmt.Sprint(r), fmt.Sprintf("%#v", r)} {
		if strings.Contains(s, "whsec_topsecret") {
			t.Fatalf("secret printed: %s", s)
		}
	}
	if c.SigningSecret != "whsec_topsecret" || r.SigningSecret != "whsec_topsecret" {
		t.Fatal("the value must stay readable")
	}
}
