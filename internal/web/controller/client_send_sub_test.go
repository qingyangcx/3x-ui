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

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/locale"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/email"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/email/emailtest"
)

const sendSubTestSubID = "alpha-secret-sub-id"

func sendSubRouter(t *testing.T) (*gin.Engine, func() []emailtest.Message) {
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
	settings := service.SettingService{}
	for name, err := range map[string]error{
		"smtpEnable":  settings.SetSmtpEnable(true),
		"smtpHost":    settings.SetSmtpHost(host),
		"smtpPort":    settings.SetSmtpPort(port),
		"smtpFrom":    settings.SetSmtpFrom("panel@example.com"),
		"smtpEncrypt": settings.SetSmtpEncryptionType("none"),
	} {
		if err != nil {
			t.Fatalf("set %s: %v", name, err)
		}
	}
	for key, value := range map[string]string{"subEnable": "true", "subURI": "https://panel.example/sub/"} {
		if err := database.GetDB().Where("key = ?", key).Delete(&model.Setting{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.GetDB().Create(&model.Setting{Key: key, Value: value}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, rec := range []model.ClientRecord{
		{Email: "alice@example.com", SubID: sendSubTestSubID, Enable: true},
		{Email: "windows-nanjing", SubID: "beta-sub-id", Enable: true},
	} {
		if err := database.GetDB().Create(&rec).Error; err != nil {
			t.Fatal(err)
		}
	}

	previous := emailService
	SetEmailService(email.NewEmailService(settings))
	t.Cleanup(func() { SetEmailService(previous) })

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("I18n", func(_ locale.I18nType, key string, _ ...string) string { return key })
		c.Next()
	})
	NewClientController(router.Group("/panel/api/clients"))
	return router, messages
}

func postSendSub(t *testing.T, router *gin.Engine, clientEmail string) (bool, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/panel/api/clients/sendSub/"+clientEmail, nil)
	req.Host = "panel.example"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return resp.Success, resp.Msg
}

func TestClientSendSubscriptionEmailHTTP(t *testing.T) {
	router, messages := sendSubRouter(t)

	t.Run("delivers to the client's address and logs without the subscription", func(t *testing.T) {
		ok, msg := postSendSub(t, router, "alice@example.com")
		if !ok || msg != "pages.clients.sendSubEmailSuccess" {
			t.Fatalf("response = %v %q, want success with the sent message", ok, msg)
		}
		got := messages()
		if len(got) != 1 || strings.Join(got[0].To, ",") != "alice@example.com" {
			t.Fatalf("delivered = %+v, want one message to alice@example.com", got)
		}
		if !strings.Contains(got[0].Data, "https://panel.example/sub/"+sendSubTestSubID) {
			t.Error("delivered mail lacks the configured subscription URL")
		}
		for _, line := range logger.GetLogs(200, "debug") {
			if strings.Contains(line, sendSubTestSubID) || strings.Contains(line, "panel.example/sub") {
				t.Fatalf("log line leaks the subscription: %q", line)
			}
		}
	})

	t.Run("rejects an identifier that is not an address", func(t *testing.T) {
		ok, msg := postSendSub(t, router, "windows-nanjing")
		if ok || !strings.HasPrefix(msg, "pages.clients.sendSubEmailInvalidAddress") {
			t.Fatalf("response = %v %q, want the invalid-address message", ok, msg)
		}
	})

	t.Run("second send within a minute is refused", func(t *testing.T) {
		ok, msg := postSendSub(t, router, "alice@example.com")
		if ok || !strings.HasPrefix(msg, "pages.clients.sendSubEmailTooSoon") {
			t.Fatalf("response = %v %q, want the rate-limit message", ok, msg)
		}
	})

	t.Run("unknown client", func(t *testing.T) {
		ok, msg := postSendSub(t, router, "nobody@example.com")
		if ok || !strings.HasPrefix(msg, "pages.clients.sendSubEmailFailed") {
			t.Fatalf("response = %v %q, want the generic failure message", ok, msg)
		}
	})
}

func TestClientSendSubscriptionEmailWithoutMailService(t *testing.T) {
	router, _ := sendSubRouter(t)
	SetEmailService(nil)
	ok, msg := postSendSub(t, router, "alice@example.com")
	if ok || !strings.HasPrefix(msg, "pages.settings.smtpNotInitialized") {
		t.Fatalf("response = %v %q, want smtpNotInitialized", ok, msg)
	}
}
