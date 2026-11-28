package controller

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/email"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/email/emailtest"
)

// The settings page reads the stage from obj, since HttpUtil keeps only
// success/msg/obj of a response.
func TestTestSmtpSendsToTypedRecipientAndReportsStageInObj(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	addr, messages := emailtest.StartServer(t)
	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	settings := service.SettingService{}
	for name, err := range map[string]error{
		"host":       settings.SetSmtpHost(host),
		"port":       settings.SetSmtpPort(port),
		"from":       settings.SetSmtpFrom("panel@example.com"),
		"encryption": settings.SetSmtpEncryptionType("none"),
	} {
		if err != nil {
			t.Fatalf("set %s: %v", name, err)
		}
	}
	previous := emailService
	SetEmailService(email.NewEmailService(settings))
	t.Cleanup(func() { SetEmailService(previous) })

	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewSettingController(router.Group("/panel/api"))
	req := httptest.NewRequest(http.MethodPost, "/panel/api/setting/testSmtp", strings.NewReader(`{"to":"ops@example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	var resp struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Obj     struct {
			Stage string `json:"stage"`
		} `json:"obj"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal %s: %v", w.Body.String(), err)
	}
	if !resp.Success || resp.Msg != "smtpTestSuccess" || resp.Obj.Stage != "send" {
		t.Fatalf("response = %s, want success with obj.stage=send", w.Body.String())
	}
	got := messages()
	if len(got) != 1 || strings.Join(got[0].To, ",") != "ops@example.com" {
		t.Fatalf("delivered = %+v, want one message to ops@example.com", got)
	}
}
