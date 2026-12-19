// Package sms delivers OTP codes: a logging sender for development and Infobip for production.
package sms

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// LogSender writes the code to the log instead of sending it. Never use it in production: it exposes OTPs.
type LogSender struct{}

var _ port.OTPSender = LogSender{}

func (LogSender) Send(ctx context.Context, mobile domain.Mobile, code string) error {
	slog.WarnContext(ctx, "OTP (log sender, not delivered)", "mobile", domain.LogSafe(mobile.Masked()), "otp", domain.LogSafe(code))
	return nil
}

type InfobipConfig struct {
	BaseURL           string
	APIKey            string
	Sender            string
	PrincipalEntityID string
	TemplateID        string
	// Message must match the DLT-approved template exactly and contain one %s for the OTP.
	Message string
}

type InfobipSender struct {
	cfg    InfobipConfig
	client *http.Client
}

var _ port.OTPSender = (*InfobipSender)(nil)

func NewInfobipSender(cfg InfobipConfig) *InfobipSender {
	return &InfobipSender{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}}
}

func (s *InfobipSender) Send(ctx context.Context, mobile domain.Mobile, code string) error {
	payload := map[string]any{"messages": []map[string]any{{
		"sender":       s.cfg.Sender,
		"destinations": []map[string]string{{"to": mobile.E164()}},
		"content":      map[string]string{"text": fmt.Sprintf(s.cfg.Message, code)},
		"options": map[string]any{"regional": map[string]any{"indiaDlt": map[string]string{
			"principalEntityId": s.cfg.PrincipalEntityID, "contentTemplateId": s.cfg.TemplateID,
		}}},
	}}}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.BaseURL+"/sms/3/messages", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "App "+s.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("infobip request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("infobip status %d: %s", resp.StatusCode, detail)
	}
	return nil
}
