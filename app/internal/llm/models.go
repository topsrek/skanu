package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The model id is never fixed in code. If the setting is empty, the id is
// taken once from GET {base}/models and remembered per base address and key.

type modelKey struct{ base, key string }

type modelEntry struct {
	id  string
	err error
	at  time.Time
}

var (
	modelMu    sync.Mutex
	modelCache = map[modelKey]modelEntry{}
)

// CachedModel returns the remembered choice without touching the network.
func CachedModel(baseURL, apiKey string) string {
	modelMu.Lock()
	defer modelMu.Unlock()
	return modelCache[modelKey{baseURL, apiKey}].id
}

// PickModel asks the endpoint for its models and chooses a text model. The
// choice is kept in memory; a failure is kept for 30 seconds so that a dead
// endpoint does not slow every request down.
func PickModel(ctx context.Context, baseURL, apiKey string) (string, error) {
	k := modelKey{baseURL, apiKey}
	modelMu.Lock()
	if e, ok := modelCache[k]; ok {
		if e.id != "" {
			modelMu.Unlock()
			return e.id, nil
		}
		if time.Since(e.at) < 30*time.Second {
			modelMu.Unlock()
			return "", e.err
		}
	}
	modelMu.Unlock()

	ids, err := ListModels(ctx, baseURL, apiKey)
	id := ""
	if err == nil {
		id = ChooseModel(ids)
		if id == "" {
			err = errors.New("Die Modellliste enthält kein geeignetes Textmodell.")
		}
	}
	modelMu.Lock()
	modelCache[k] = modelEntry{id: id, err: err, at: time.Now()}
	modelMu.Unlock()
	return id, err
}

// ModelInfo is one line of GET {base}/models.
type ModelInfo struct {
	ID      string `json:"id"`
	Created int64  `json:"created"`
}

// ListModels reads GET {base}/models.
func ListModels(ctx context.Context, baseURL, apiKey string) ([]ModelInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Modellliste nicht abrufbar: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, fmt.Errorf("Modellliste nicht abrufbar (Status %d): %s", res.StatusCode, clipText(string(raw), 200))
	}
	var body struct {
		Data   []ModelInfo `json:"data"`
		Models []ModelInfo `json:"models"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		var list []ModelInfo
		if json.Unmarshal(raw, &list) != nil {
			return nil, errors.New("Modellliste ist kein lesbares JSON.")
		}
		return list, nil
	}
	return append(body.Data, body.Models...), nil
}

var (
	versionRe  = regexp.MustCompile(`^[a-z]+-(\d+)(?:[.\-](\d{1,2}))?(?:$|[^0-9])`)
	notTextual = []string{"image", "imagine", "vision", "embed", "tts", "audio", "voice", "video", "whisper", "moderation", "rerank"}
	smaller    = []string{"mini", "nano", "code", "lite", "small"}
)

// ChooseModel picks a text model: ids with "grok" first, no image, vision or
// embedding models, the highest main version, the full model before its
// small variants, then the newest.
func ChooseModel(models []ModelInfo) string {
	type cand struct {
		ModelInfo
		grok    bool
		version float64
		small   bool
	}
	var cs []cand
next:
	for _, m := range models {
		id := strings.ToLower(m.ID)
		if id == "" {
			continue
		}
		for _, w := range notTextual {
			if strings.Contains(id, w) {
				continue next
			}
		}
		c := cand{ModelInfo: m, grok: strings.Contains(id, "grok")}
		name := id
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		if mm := versionRe.FindStringSubmatch(name); mm != nil {
			major, _ := strconv.Atoi(mm[1])
			c.version = float64(major)
			if mm[2] != "" {
				minor, _ := strconv.Atoi(mm[2])
				c.version += float64(minor) / 100
			}
		}
		for _, w := range smaller {
			if strings.Contains(id, w) {
				c.small = true
			}
		}
		cs = append(cs, c)
	}
	if len(cs) == 0 {
		return ""
	}
	sort.SliceStable(cs, func(i, j int) bool {
		a, b := cs[i], cs[j]
		if a.grok != b.grok {
			return a.grok
		}
		if a.version != b.version {
			return a.version > b.version
		}
		if a.small != b.small {
			return !a.small
		}
		if a.Created != b.Created {
			return a.Created > b.Created
		}
		if len(a.ID) != len(b.ID) {
			return len(a.ID) < len(b.ID)
		}
		return a.ID < b.ID
	})
	return cs[0].ID
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}
