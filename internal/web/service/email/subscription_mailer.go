package email

import (
	"errors"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/sub"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

var (
	ErrSMTPDisabled            = errors.New("smtp is disabled in settings")
	ErrRecipientInvalid        = errors.New("client email is not a mail address")
	ErrSubscriptionUnavailable = errors.New("client has no subscription link")
	ErrSendTooSoon             = errors.New("a subscription email went to this client less than a minute ago")
)

const subscriptionSendCooldown = time.Minute

// SubscriptionMailer mails a client its own subscription link, at most once
// per client per cooldown.
type SubscriptionMailer struct {
	settings service.SettingService
	clients  service.ClientService
	email    *EmailService
	sent     *sendClock
}

func NewSubscriptionMailer(settings service.SettingService, clients service.ClientService, email *EmailService) *SubscriptionMailer {
	return &SubscriptionMailer{
		settings: settings,
		clients:  clients,
		email:    email,
		sent:     &sendClock{last: map[int]time.Time{}, now: time.Now, cooldown: subscriptionSendCooldown},
	}
}

// Send mails the client identified by clientEmail; host is the panel request
// host used when no subscription URI is configured.
func (m *SubscriptionMailer) Send(host, clientEmail string) error {
	enabled, err := m.settings.GetSmtpEnable()
	if err != nil {
		return err
	}
	if !enabled {
		return ErrSMTPDisabled
	}
	rec, err := m.clients.GetRecordByEmail(nil, clientEmail)
	if err != nil {
		return err
	}
	to, err := recipientAddress(rec.Email)
	if err != nil {
		return err
	}
	subEnable, err := m.settings.GetSubEnable()
	if err != nil {
		return err
	}
	if !subEnable || rec.SubID == "" {
		return ErrSubscriptionUnavailable
	}
	release, ok := m.sent.reserve(rec.Id)
	if !ok {
		return ErrSendTooSoon
	}
	content := m.subscriptionLinks(host, rec.SubID)
	content.ClientName = rec.Email
	content.Title, _ = m.settings.GetSubTitle()
	content.SupportURL, _ = m.settings.GetSubSupportUrl()
	err = m.email.SendSubscription(to, content)
	if err != nil {
		release()
		return err
	}
	logger.Infof("subscription email sent to client %q (id %d)", rec.Email, rec.Id)
	return nil
}

// recipientAddress accepts only a bare addr-spec: the client email field is an
// identifier first, and names like "windows-nanjing" must not reach SMTP.
func recipientAddress(clientEmail string) (string, error) {
	trimmed := strings.TrimSpace(clientEmail)
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil || parsed.Name != "" || parsed.Address != trimmed {
		return "", ErrRecipientInvalid
	}
	return parsed.Address, nil
}

// subscriptionLinks builds the URLs exactly as the public subscription page
// does, so a reverse-proxied subURI also fronts the JSON and Clash links.
func (m *SubscriptionMailer) subscriptionLinks(host, subID string) SubscriptionMail {
	subPath, _ := m.settings.GetSubPath()
	jsonPath, _ := m.settings.GetSubJsonPath()
	clashPath, _ := m.settings.GetSubClashPath()
	var links SubscriptionMail
	links.SubURL, links.JsonURL, links.ClashURL = sub.NewSubService("").ForRequest(host).BuildURLs(subPath, jsonPath, clashPath, subID)
	if on, _ := m.settings.GetSubJsonEnable(); !on {
		links.JsonURL = ""
	}
	if on, _ := m.settings.GetSubClashEnable(); !on {
		links.ClashURL = ""
	}
	return links
}

// sendClock claims a client's slot before delivery so concurrent clicks
// cannot both send; a failed delivery hands the slot back for an instant retry.
type sendClock struct {
	mu       sync.Mutex
	last     map[int]time.Time
	now      func() time.Time
	cooldown time.Duration
}

func (c *sendClock) reserve(clientID int) (release func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for id, at := range c.last {
		if now.Sub(at) >= c.cooldown {
			delete(c.last, id)
		}
	}
	if _, busy := c.last[clientID]; busy {
		return nil, false
	}
	c.last[clientID] = now
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.last, clientID)
	}, true
}
