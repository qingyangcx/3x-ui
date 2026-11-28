package email

import (
	"bytes"
	"embed"
	"encoding/base64"
	"fmt"
	htmltemplate "html/template"
	"io"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strings"
	texttemplate "text/template"

	"github.com/skip2/go-qrcode"
)

//go:embed templates/subscription.html.tmpl templates/subscription.txt.tmpl
var subscriptionTemplates embed.FS

var (
	subscriptionHTML = htmltemplate.Must(htmltemplate.ParseFS(subscriptionTemplates, "templates/subscription.html.tmpl"))
	subscriptionText = texttemplate.Must(texttemplate.ParseFS(subscriptionTemplates, "templates/subscription.txt.tmpl"))
)

// SubscriptionMail is what the guide templates render; blank JsonURL / ClashURL
// drop their sections.
type SubscriptionMail struct {
	ClientName string
	Title      string
	SupportURL string
	SubURL     string
	JsonURL    string
	ClashURL   string
}

type subscriptionView struct {
	SubscriptionMail
	QRSrc htmltemplate.URL
}

const qrPixels = 320

// SendSubscription mails the subscription guide to one address: a plain-text
// and an HTML alternative, plus the QR of SubURL as an inline image.
func (s *EmailService) SendSubscription(to string, m SubscriptionMail) error {
	t, err := s.transport()
	if err != nil {
		return err
	}
	qr, err := qrcode.Encode(m.SubURL, qrcode.Medium, qrPixels)
	if err != nil {
		return fmt.Errorf("encode subscription qr: %w", err)
	}
	cid := newMessageID(t.from)
	view := subscriptionView{SubscriptionMail: m, QRSrc: htmltemplate.URL("cid:" + strings.Trim(cid, "<>"))}

	var text, html bytes.Buffer
	if err := subscriptionText.Execute(&text, view); err != nil {
		return fmt.Errorf("render subscription text: %w", err)
	}
	if err := subscriptionHTML.Execute(&html, view); err != nil {
		return fmt.Errorf("render subscription html: %w", err)
	}

	subject := "订阅链接 / Subscription link"
	if m.Title != "" {
		subject = m.Title + " · " + subject
	}
	msg, err := buildRelatedMessage(t.from, t.fromName, []string{to}, subject, text.Bytes(), html.Bytes(), cid, qr)
	if err != nil {
		return err
	}
	return s.deliver(t, []string{to}, msg)
}

// buildRelatedMessage nests multipart/alternative(text, html) and the inline
// PNG inside multipart/related, as mail clients expect for cid: images.
func buildRelatedMessage(fromAddr, fromName string, to []string, subject string, text, html []byte, imageCID string, imagePNG []byte) ([]byte, error) {
	var alt bytes.Buffer
	altWriter := multipart.NewWriter(&alt)
	for _, part := range []struct {
		contentType string
		body        []byte
	}{
		{"text/plain; charset=utf-8", text},
		{"text/html; charset=utf-8", html},
	} {
		w, err := altWriter.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.contentType},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write(part.body); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := altWriter.Close(); err != nil {
		return nil, err
	}

	var msg bytes.Buffer
	writeMessageHeader(&msg, fromAddr, fromName, to, subject)
	related := multipart.NewWriter(&msg)
	fmt.Fprintf(&msg, "Content-Type: multipart/related; boundary=%q; type=\"multipart/alternative\"\r\n\r\n", related.Boundary())

	altPart, err := related.CreatePart(textproto.MIMEHeader{
		"Content-Type": {fmt.Sprintf("multipart/alternative; boundary=%q", altWriter.Boundary())},
	})
	if err != nil {
		return nil, err
	}
	if _, err := altPart.Write(alt.Bytes()); err != nil {
		return nil, err
	}

	imgPart, err := related.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {`image/png; name="subscription-qr.png"`},
		"Content-Transfer-Encoding": {"base64"},
		"Content-ID":                {imageCID},
		"Content-Disposition":       {`inline; filename="subscription-qr.png"`},
	})
	if err != nil {
		return nil, err
	}
	if err := writeBase64Lines(imgPart, imagePNG); err != nil {
		return nil, err
	}
	if err := related.Close(); err != nil {
		return nil, err
	}
	return msg.Bytes(), nil
}

// writeBase64Lines wraps at 76 columns, the RFC 2045 limit for a body line.
func writeBase64Lines(w io.Writer, data []byte) error {
	encoded := base64.StdEncoding.EncodeToString(data)
	for len(encoded) > 0 {
		n := min(76, len(encoded))
		if _, err := fmt.Fprintf(w, "%s\r\n", encoded[:n]); err != nil {
			return err
		}
		encoded = encoded[n:]
	}
	return nil
}
