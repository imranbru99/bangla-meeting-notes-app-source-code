package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Transcribe sends a recording to the /audio/transcriptions address of the service and returns its text.
// lang is a language code such as "bn", or empty when the service should find out.
func (m Model) Transcribe(ctx context.Context, name string, sound []byte, lang string) (string, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, err := w.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	_, _ = f.Write(sound)
	_ = w.WriteField("model", m.Name)
	_ = w.WriteField("response_format", "json")
	if lang != "" {
		_ = w.WriteField("language", lang)
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	rq, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(m.Base, "/")+"/audio/transcriptions", &b)
	if err != nil {
		return "", err
	}
	rq.Header.Set("Content-Type", w.FormDataContentType())
	if m.Key != "" {
		rq.Header.Set("Authorization", "Bearer "+m.Key)
	}
	rs, err := Client(m.AllowPrivate, 10*time.Minute).Do(rq)
	if err != nil {
		return "", unreachable(err)
	}
	defer rs.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(rs.Body, 8<<20))
	if err != nil {
		return "", unreachable(err)
	}
	if rs.StatusCode != 200 {
		return "", refused(rs.StatusCode, raw)
	}
	var out struct{ Text *string }
	if json.Unmarshal(raw, &out) != nil || out.Text == nil {
		return "", unreadable()
	}
	return strings.TrimSpace(*out.Text), nil
}
