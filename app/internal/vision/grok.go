package vision

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultGrokBaseURL  = "https://api.x.ai/v1"
	DefaultGrokOCRModel = "grok-4.20-non-reasoning"
)

// ErrNoGrokKey wird geliefert, wenn für Grok-OCR kein LLM-Schlüssel gesetzt ist.
var ErrNoGrokKey = errors.New("kein LLM-Schlüssel hinterlegt")

// GrokOCRClient ruft das OpenAI-kompatible Chat-Completions-API (Vorgabe xAI/Grok)
// mit Bilddaten für die Texterkennung auf.
type GrokOCRClient struct {
	BaseURL   string // Vorgabe https://api.x.ai/v1
	Key       string
	Model     string       // Vorgabe grok-4.20-non-reasoning
	HTTP      *http.Client // Vorgabe mit 60 s Zeitlimit
	DumpDir   string       // wenn gesetzt: jede rohe Antwort als JSON-Datei dorthin
	RetryWait func(try int) time.Duration
}

func (c *GrokOCRClient) dump(req any, status int, raw []byte, callErr error) {
	if c.DumpDir == "" {
		return
	}
	entry := map[string]any{"art": "ocr", "zeit": time.Now().Format(time.RFC3339), "anfrage": req, "status": status}
	if json.Valid(raw) {
		entry["antwort"] = json.RawMessage(raw)
	} else {
		entry["antwort"] = string(raw)
	}
	if callErr != nil {
		entry["fehler"] = callErr.Error()
	}
	b, err := json.MarshalIndent(entry, "", "  ")
	if err != nil || os.MkdirAll(c.DumpDir, 0o755) != nil {
		return
	}
	name := fmt.Sprintf("grok_ocr_%s_%03d.json", time.Now().Format("20060102_150405.000"), dumpSeq.Add(1)%1000)
	_ = os.WriteFile(filepath.Join(c.DumpDir, name), b, 0o644)
}

func (c *GrokOCRClient) post(ctx context.Context, body, dumpReq any, check func([]byte) error) error {
	if strings.TrimSpace(c.Key) == "" {
		return ErrNoGrokKey
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("Anfrage an Grok kann nicht erstellt werden: %w", err)
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = DefaultGrokBaseURL
	}
	hc := c.HTTP
	if hc == nil {
		hc = defaultHTTP
	}
	var last error
	for try := 0; try < 3; try++ {
		if try > 0 {
			wait := time.Duration(try*try) * time.Second
			if c.RetryWait != nil {
				wait = c.RetryWait(try)
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("Anfrage an Grok abgebrochen: %w", ctx.Err())
			case <-time.After(wait):
			}
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("Anfrage an Grok kann nicht erstellt werden: %w", err)
		}
		r.Header.Set("Authorization", "Bearer "+c.Key)
		r.Header.Set("Content-Type", "application/json")
		res, err := hc.Do(r)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("Anfrage an Grok abgebrochen: %w", ctx.Err())
			}
			last = fmt.Errorf("Grok ist nicht erreichbar: %w", err)
			c.dump(dumpReq, 0, nil, last)
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		res.Body.Close()
		switch {
		case rerr != nil:
			last = fmt.Errorf("Antwort von Grok kann nicht gelesen werden: %w", rerr)
		case res.StatusCode == 429:
			last = errors.New("Grok meldet zu viele Anfragen (429)")
		case res.StatusCode >= 500:
			last = fmt.Errorf("Grok meldet einen Serverfehler (%d)", res.StatusCode)
		case res.StatusCode == 401 || res.StatusCode == 403:
			err := fmt.Errorf("Grok lehnt den Schlüssel ab (%d): %.300s", res.StatusCode, raw)
			c.dump(dumpReq, res.StatusCode, raw, err)
			return err
		case res.StatusCode != 200:
			err := fmt.Errorf("Grok lehnt die Anfrage ab (%d): %.300s", res.StatusCode, raw)
			c.dump(dumpReq, res.StatusCode, raw, err)
			return err
		default:
			last = check(raw)
		}
		c.dump(dumpReq, res.StatusCode, raw, last)
		if last == nil {
			return nil
		}
	}
	return last
}

// OCR erkennt den Text des Dokuments über das OpenAI-kompatible Chat-Completions-API.
// Bei weniger als 20 Zeichen wird einmal wiederholt; bleibt es dabei, kommt der kurze Text
// zusammen mit ErrNoText zurück.
func (c *GrokOCRClient) OCR(ctx context.Context, jpg []byte, lang string) (string, error) {
	if strings.TrimSpace(c.Key) == "" {
		return "", ErrNoGrokKey
	}
	model := strings.TrimSpace(c.Model)
	if model == "" {
		model = DefaultGrokOCRModel
	}
	prompt := OCRPrompt(lang)
	build := func(url string) map[string]any {
		return map[string]any{
			"model": model,
			"messages": []any{map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": prompt},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}},
			}}},
			"temperature": 0.0,
			"max_tokens":  2048,
		}
	}
	var text string
	for attempt := 0; attempt < 2; attempt++ {
		err := c.post(ctx, build(dataURL(jpg)), build(fmt.Sprintf("<JPEG, %d Bytes>", len(jpg))), func(raw []byte) error {
			var out struct {
				Choices []struct {
					Message struct {
						Content json.RawMessage `json:"content"`
					} `json:"message"`
				} `json:"choices"`
			}
			if err := json.Unmarshal(raw, &out); err != nil {
				return fmt.Errorf("Antwort von Grok ist kein gültiges JSON: %w", err)
			}
			if len(out.Choices) == 0 {
				return errors.New("Antwort von Grok enthält keinen Text")
			}
			text = contentText(out.Choices[0].Message.Content)
			return nil
		})
		if err != nil {
			return "", err
		}
		text = strings.TrimSpace(thinkRe.ReplaceAllString(text, ""))
		if len([]rune(text)) >= 20 {
			return text, nil
		}
	}
	return text, ErrNoText
}
