package email

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/email/emailtest"
)

// smtpSettings points the panel at a fake server on a throwaway database and
// returns the recorded deliveries.
func smtpSettings(t *testing.T) (service.SettingService, func() []emailtest.Message) {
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
		"enable":     s.SetSmtpEnable(true),
		"host":       s.SetSmtpHost(host),
		"port":       s.SetSmtpPort(port),
		"from":       s.SetSmtpFrom("panel@example.com"),
		"fromName":   s.SetSmtpFromName("Panel"),
		"encryption": s.SetSmtpEncryptionType("none"),
	} {
		if err != nil {
			t.Fatalf("set %s: %v", name, err)
		}
	}
	return s, messages
}

type mimePart struct {
	mediaType string
	header    map[string]string
	body      []byte
	children  []mimePart
}

// parseMIME decodes transfer encodings and recurses into multipart bodies.
func parseMIME(t *testing.T, contentType, encoding string, r io.Reader) mimePart {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("Content-Type %q: %v", contentType, err)
	}
	part := mimePart{mediaType: mediaType, header: map[string]string{}}
	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(r, params["boundary"])
		for {
			p, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				return part
			}
			if err != nil {
				t.Fatalf("next part of %s: %v", mediaType, err)
			}
			child := parseMIME(t, p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p)
			for k := range p.Header {
				child.header[k] = p.Header.Get(k)
			}
			part.children = append(part.children, child)
		}
	}
	switch strings.ToLower(encoding) {
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	}
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read %s body: %v", mediaType, err)
	}
	part.body = body
	return part
}

func deliveredMessage(t *testing.T, messages func() []emailtest.Message) (*mail.Message, mimePart) {
	t.Helper()
	got := messages()
	if len(got) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(got))
	}
	msg, err := mail.ReadMessage(strings.NewReader(got[0].Data))
	if err != nil {
		t.Fatalf("delivered data is not RFC 5322: %v", err)
	}
	return msg, parseMIME(t, msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Body)
}

func TestSendSubscriptionBuildsAlternativeBodiesWithInlineQR(t *testing.T) {
	settings, messages := smtpSettings(t)
	m := SubscriptionMail{
		ClientName: "alice",
		SubURL:     "https://panel.example/sub/alpha-sub-id",
		JsonURL:    "https://panel.example/json/alpha-sub-id",
	}
	if err := NewEmailService(settings).SendSubscription("alice@example.com", m); err != nil {
		t.Fatalf("SendSubscription: %v", err)
	}

	msg, root := deliveredMessage(t, messages)
	subject, err := (&mime.WordDecoder{}).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatalf("subject does not decode: %v", err)
	}
	if !strings.Contains(subject, "订阅") || !strings.Contains(subject, "Subscription") {
		t.Errorf("subject = %q, want bilingual subscription subject", subject)
	}
	if msg.Header.Get("To") != "alice@example.com" {
		t.Errorf("To = %q, want the client address", msg.Header.Get("To"))
	}

	if root.mediaType != "multipart/related" || len(root.children) != 2 {
		t.Fatalf("root = %s with %d parts, want multipart/related with 2", root.mediaType, len(root.children))
	}
	alt, img := root.children[0], root.children[1]
	if alt.mediaType != "multipart/alternative" || len(alt.children) != 2 {
		t.Fatalf("first part = %s with %d parts, want multipart/alternative with 2", alt.mediaType, len(alt.children))
	}
	text, html := alt.children[0], alt.children[1]
	if text.mediaType != "text/plain" || html.mediaType != "text/html" {
		t.Fatalf("alternative order = %s, %s; want text/plain then text/html", text.mediaType, html.mediaType)
	}

	if img.mediaType != "image/png" {
		t.Fatalf("second part = %s, want image/png", img.mediaType)
	}
	cid := strings.Trim(img.header["Content-Id"], "<>")
	if cid == "" {
		t.Fatal("inline image has no Content-ID")
	}
	if !strings.Contains(string(html.body), `src="cid:`+cid+`"`) {
		t.Errorf("html does not reference the QR part by cid:%s", cid)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(img.body)); err != nil || cfg.Width == 0 {
		t.Errorf("inline part is not a PNG (%v)", err)
	}

	for name, body := range map[string]string{"text": string(text.body), "html": string(html.body)} {
		for _, want := range []string{m.SubURL, m.JsonURL, "推荐客户端", "导入订阅", "更新订阅", "选择节点", "常见问题", "Recommended apps", "FAQ", "v2rayN", "Shadowrocket", "v2rayNG"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s body lacks %q", name, want)
			}
		}
		if strings.Contains(body, "Clash") {
			t.Errorf("%s body mentions Clash although no Clash URL was given", name)
		}
	}
}

func TestSendSubscriptionIncludesClashOnlyWhenGiven(t *testing.T) {
	settings, messages := smtpSettings(t)
	m := SubscriptionMail{
		ClientName: "alice",
		SubURL:     "https://panel.example/sub/alpha-sub-id",
		ClashURL:   "https://panel.example/clash/alpha-sub-id",
	}
	if err := NewEmailService(settings).SendSubscription("alice@example.com", m); err != nil {
		t.Fatalf("SendSubscription: %v", err)
	}
	_, root := deliveredMessage(t, messages)
	for _, part := range root.children[0].children {
		if !strings.Contains(string(part.body), m.ClashURL) {
			t.Errorf("%s body lacks the Clash URL", part.mediaType)
		}
		if strings.Contains(string(part.body), "/json/") {
			t.Errorf("%s body carries a JSON URL although none was given", part.mediaType)
		}
	}
}

func seedClient(t *testing.T, email, subID string) *model.ClientRecord {
	t.Helper()
	rec := &model.ClientRecord{Email: email, SubID: subID, Enable: true}
	if err := database.GetDB().Create(rec).Error; err != nil {
		t.Fatal(err)
	}
	return rec
}

// putSetting writes a row the SettingService has no setter for.
func putSetting(t *testing.T, key, value string) {
	t.Helper()
	db := database.GetDB()
	if err := db.Where("key = ?", key).Delete(&model.Setting{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Setting{Key: key, Value: value}).Error; err != nil {
		t.Fatal(err)
	}
}

func subscriptionMailer(t *testing.T, settings service.SettingService) *SubscriptionMailer {
	t.Helper()
	putSetting(t, "subEnable", "true")
	putSetting(t, "subPort", "2096")
	putSetting(t, "subPath", "/sub/")
	return NewSubscriptionMailer(settings, service.ClientService{}, NewEmailService(settings))
}

func TestSubscriptionMailerRejectsClientWhoseEmailIsNotAnAddress(t *testing.T) {
	settings, messages := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	for _, email := range []string{"windows-nanjing", "Alice <alice@example.com>", "alice@"} {
		seedClient(t, email, "sub-"+strconv.Itoa(len(email)))
		if err := mailer.Send("panel.example", email); !errors.Is(err, ErrRecipientInvalid) {
			t.Errorf("Send(%q) = %v, want ErrRecipientInvalid", email, err)
		}
	}
	if got := messages(); len(got) != 0 {
		t.Fatalf("delivered %d messages to non-addresses", len(got))
	}
}

func TestSubscriptionMailerRequiresSMTPEnabled(t *testing.T) {
	settings, messages := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	seedClient(t, "alice@example.com", "alpha")
	if err := settings.SetSmtpEnable(false); err != nil {
		t.Fatal(err)
	}
	if err := mailer.Send("panel.example", "alice@example.com"); !errors.Is(err, ErrSMTPDisabled) {
		t.Fatalf("Send = %v, want ErrSMTPDisabled", err)
	}
	if got := messages(); len(got) != 0 {
		t.Fatalf("delivered %d messages with SMTP disabled", len(got))
	}
}

func TestSubscriptionMailerNeedsASubscriptionLink(t *testing.T) {
	settings, _ := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	seedClient(t, "nosub@example.com", "")
	if err := mailer.Send("panel.example", "nosub@example.com"); !errors.Is(err, ErrSubscriptionUnavailable) {
		t.Errorf("client without subId: Send = %v, want ErrSubscriptionUnavailable", err)
	}
	seedClient(t, "alice@example.com", "alpha")
	putSetting(t, "subEnable", "false")
	if err := mailer.Send("panel.example", "alice@example.com"); !errors.Is(err, ErrSubscriptionUnavailable) {
		t.Errorf("subscription disabled: Send = %v, want ErrSubscriptionUnavailable", err)
	}
}

func TestSubscriptionMailerBuildsURLsLikeTheClientPage(t *testing.T) {
	settings, messages := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	seedClient(t, "alice@example.com", "alpha-sub-id")
	putSetting(t, "subJsonEnable", "true")
	putSetting(t, "subJsonURI", "https://cdn.example/json")
	putSetting(t, "subClashEnable", "false")
	putSetting(t, "subClashURI", "https://cdn.example/clash/")
	if err := mailer.Send("panel.example", "alice@example.com"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	_, root := deliveredMessage(t, messages)
	text := string(root.children[0].children[0].body)
	for _, want := range []string{"http://panel.example:2096/sub/alpha-sub-id", "https://cdn.example/json/alpha-sub-id"} {
		if !strings.Contains(text, want) {
			t.Errorf("text body lacks %q", want)
		}
	}
	if strings.Contains(text, "cdn.example/clash") {
		t.Error("text body carries the Clash URL although Clash subscriptions are disabled")
	}
}

func TestSubscriptionMailerAllowsOneSendPerClientPerMinute(t *testing.T) {
	settings, messages := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	now := time.Now()
	mailer.sent.now = func() time.Time { return now }
	seedClient(t, "alice@example.com", "alpha")
	seedClient(t, "bob@example.com", "beta")

	if err := mailer.Send("panel.example", "alice@example.com"); err != nil {
		t.Fatalf("first send: %v", err)
	}
	if err := mailer.Send("panel.example", "alice@example.com"); !errors.Is(err, ErrSendTooSoon) {
		t.Fatalf("second send within a minute = %v, want ErrSendTooSoon", err)
	}
	if err := mailer.Send("panel.example", "bob@example.com"); err != nil {
		t.Fatalf("another client is limited independently: %v", err)
	}
	now = now.Add(61 * time.Second)
	if err := mailer.Send("panel.example", "alice@example.com"); err != nil {
		t.Fatalf("send after the cooldown: %v", err)
	}
	if got := messages(); len(got) != 3 {
		t.Fatalf("delivered %d messages, want 3", len(got))
	}
}

func TestSubscriptionMailerFailedSendDoesNotConsumeTheSlot(t *testing.T) {
	settings, _ := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	seedClient(t, "alice@example.com", "alpha")
	if err := settings.SetSmtpPort(1); err != nil {
		t.Fatal(err)
	}
	first := mailer.Send("panel.example", "alice@example.com")
	if first == nil || errors.Is(first, ErrSendTooSoon) {
		t.Fatalf("send to a closed port = %v, want an SMTP error", first)
	}
	if err := mailer.Send("panel.example", "alice@example.com"); errors.Is(err, ErrSendTooSoon) {
		t.Fatal("a failed send must not start the per-client cooldown")
	}
}

// A double click fires two requests at once; only one may reach the client.
func TestSubscriptionMailerConcurrentSendsDeliverOnce(t *testing.T) {
	settings, messages := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	seedClient(t, "alice@example.com", "alpha")

	const attempts = 5
	start := make(chan struct{})
	errs := make(chan error, attempts)
	for range attempts {
		go func() {
			<-start
			errs <- mailer.Send("panel.example", "alice@example.com")
		}()
	}
	close(start)
	delivered, refused := 0, 0
	for range attempts {
		switch err := <-errs; {
		case err == nil:
			delivered++
		case errors.Is(err, ErrSendTooSoon):
			refused++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if delivered != 1 || refused != attempts-1 || len(messages()) != 1 {
		t.Fatalf("delivered=%d refused=%d messages=%d, want 1/%d/1", delivered, refused, len(messages()), attempts-1)
	}
}

// Behind a reverse proxy only subURI is configured; the JSON and Clash links
// must ride the same proxy host, as on the public subscription page.
func TestSubscriptionMailerDerivesJSONAndClashFromConfiguredSubURI(t *testing.T) {
	settings, messages := smtpSettings(t)
	mailer := subscriptionMailer(t, settings)
	seedClient(t, "alice@example.com", "alpha-sub-id")
	putSetting(t, "subURI", "https://proxy.example/s/")
	putSetting(t, "subJsonEnable", "true")
	putSetting(t, "subJsonPath", "/json/")
	putSetting(t, "subClashEnable", "true")
	putSetting(t, "subClashPath", "/clash/")
	if err := mailer.Send("panel.example", "alice@example.com"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	_, root := deliveredMessage(t, messages)
	text := string(root.children[0].children[0].body)
	for _, want := range []string{
		"https://proxy.example/s/alpha-sub-id",
		"https://proxy.example/json/alpha-sub-id",
		"https://proxy.example/clash/alpha-sub-id",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text body lacks %q", want)
		}
	}
}
