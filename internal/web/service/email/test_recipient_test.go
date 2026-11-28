package email

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/email/emailtest"
)

// The test mail goes to the typed address, else the configured recipients, else
// the sender, so SMTP can be verified before any notification recipient exists.
func TestConnectionPicksTheTestRecipient(t *testing.T) {
	cases := []struct {
		name   string
		to     string
		smtpTo string
		want   []string
	}{
		{"explicit address wins", "ops@example.com", "admin@example.com", []string{"ops@example.com"}},
		{"configured recipients", "", "admin@example.com, second@example.com", []string{"admin@example.com", "second@example.com"}},
		{"sender when nothing is configured", "", "", []string{"panel@example.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, messages := testRecipientSettings(t, tc.smtpTo)
			got := NewEmailService(s).TestConnection(tc.to)
			if want := (SMTPTestResult{Success: true, Stage: "send", Message: "smtpTestSuccess"}); got != want {
				t.Fatalf("TestConnection(%q) = %+v, want %+v", tc.to, got, want)
			}
			delivered := messages()
			if len(delivered) != 1 {
				t.Fatalf("delivered %d messages, want 1", len(delivered))
			}
			if rcpt := strings.Join(delivered[0].To, ","); rcpt != strings.Join(tc.want, ",") {
				t.Errorf("RCPT TO = %q, want %q", rcpt, strings.Join(tc.want, ","))
			}
		})
	}
}

// A typed address goes straight into RCPT TO and the To header, so anything
// but a bare addr-spec is refused before the server is contacted.
func TestConnectionRejectsMalformedTestRecipient(t *testing.T) {
	for _, to := range []string{"windows-nanjing", "ops@example.com\r\nBcc: x@example.com", "Ops <ops@example.com>"} {
		s, messages := testRecipientSettings(t, "admin@example.com")
		got := NewEmailService(s).TestConnection(to)
		if want := (SMTPTestResult{Success: false, Stage: "send", Message: "smtpInvalidRecipient"}); got != want {
			t.Errorf("TestConnection(%q) = %+v, want %+v", to, got, want)
		}
		if n := len(messages()); n != 0 {
			t.Errorf("TestConnection(%q) delivered %d messages", to, n)
		}
	}
}

func testRecipientSettings(t *testing.T, smtpTo string) (service.SettingService, func() []emailtest.Message) {
	t.Helper()
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	addr, messages := emailtest.StartServer(t)
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	s := service.SettingService{}
	for name, err := range map[string]error{
		"host":       s.SetSmtpHost(host),
		"port":       s.SetSmtpPort(port),
		"from":       s.SetSmtpFrom("panel@example.com"),
		"to":         s.SetSmtpTo(smtpTo),
		"encryption": s.SetSmtpEncryptionType("none"),
	} {
		if err != nil {
			t.Fatalf("set %s: %v", name, err)
		}
	}
	return s, messages
}
