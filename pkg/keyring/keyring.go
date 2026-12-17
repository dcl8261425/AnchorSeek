// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package keyring

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/anchorseek/anchorseek/pkg/protocol"
)

const (
	TokenHubDefaultChatURL = "https://tokenhub.tencentmaas.com/v1/chat/completions"
	TokenHubDefaultModel   = "hy4-flash"
	LegacyHunyuanHost      = "api.hunyuan.cloud.tencent.com"
)

// Vault manages ProviderConfigs and keeps secret API keys encrypted via OS-native
// primitives (Windows DPAPI CryptProtectData on Windows; 0600 AES-256-GCM keyfile
// on macOS/Linux; AndroidKeyStore on Android) — strictly outside SQLite .db backups.
type Vault struct {
	mu         sync.Mutex
	configPath string
	items      []protocol.ProviderConfig
}

func DefaultProviders() []protocol.ProviderConfig {
	now := time.Now().UnixMilli()
	return []protocol.ProviderConfig{
		{
			ProviderID:   "glm_free",
			DisplayName:  "智谱 GLM-4-Flash (永久¥0)",
			OfficialURL:  "https://open.bigmodel.cn/api/paas/v4/chat/completions",
			ModelID:      "glm-4-flash",
			HasNativeWeb: false,
			IsFreeZero:   true,
			Enabled:      true,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:    "gemini",
			DisplayName:   "Gemini",
			OfficialURL:   "https://generativelanguage.googleapis.com/v1beta",
			ModelID:       "gemini-2.5-flash",
			HasNativeWeb:  true,
			IsFreeZero:    false,
			Enabled:       true,
			IsAdjudicator: true,
			TimeoutSec:    protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:   now,
		},
		{
			ProviderID:   "qwen",
			DisplayName:  "千问",
			OfficialURL:  "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions",
			ModelID:      "qwen-plus",
			HasNativeWeb: true,
			Enabled:      true,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:   "hunyuan",
			DisplayName:  "混元 (TokenHub)",
			OfficialURL:  TokenHubDefaultChatURL,
			ModelID:      TokenHubDefaultModel,
			HasNativeWeb: true,
			Enabled:      true,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:   "doubao",
			DisplayName:  "豆包 (火山方舟)",
			OfficialURL:  "https://ark.cn-beijing.volces.com/api/v3/responses",
			ModelID:      "doubao-seed-1-6-250615",
			HasNativeWeb: true,
			Enabled:      false,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:   "deepseek",
			DisplayName:  "DeepSeek",
			OfficialURL:  "https://api.deepseek.com/chat/completions",
			ModelID:      "deepseek-chat",
			HasNativeWeb: false,
			Enabled:      false,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:   "openai",
			DisplayName:  "OpenAI",
			OfficialURL:  "https://api.openai.com/v1/responses",
			ModelID:      "gpt-4.1-mini",
			HasNativeWeb: true,
			Enabled:      false,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:   "claude",
			DisplayName:  "Claude",
			OfficialURL:  "https://api.anthropic.com/v1/messages",
			ModelID:      "claude-sonnet-4-20250514",
			HasNativeWeb: true,
			Enabled:      false,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:   "ollama",
			DisplayName:  "本地 Ollama (¥0)",
			OfficialURL:  "http://127.0.0.1:11434/v1/chat/completions",
			ModelID:      "qwen2.5:7b",
			HasNativeWeb: false,
			IsFreeZero:   true,
			Enabled:      false,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
		{
			ProviderID:   "openrouter",
			DisplayName:  "OpenRouter",
			OfficialURL:  "https://openrouter.ai/api/v1/chat/completions",
			ModelID:      "google/gemini-2.5-flash",
			HasNativeWeb: false,
			Enabled:      false,
			TimeoutSec:   protocol.DefaultProviderTimeoutSec,
			UpdatedAtMS:  now,
		},
	}
}

// MigrateLegacyHunyuanConfig upgrades saved v1.0.0/v1.0.1 Hunyuan configurations seamlessly to
// Tencent Cloud TokenHub when the endpoint still points to retired api.hunyuan.cloud.tencent.com
// AND either no legacy key is set, the retired hunyuan-turbos-latest model is selected,
// a TokenHub Hy3/Hy4 model (hy*) was typed in, or a TokenHub sk-* API key was pasted.
func MigrateLegacyHunyuanConfig(items []protocol.ProviderConfig) bool {
	changed := false
	for i := range items {
		normT := protocol.NormalizeTimeoutSec(items[i].TimeoutSec)
		if items[i].TimeoutSec != normT {
			items[i].TimeoutSec = normT
			changed = true
		}
		if items[i].ProviderID != "hunyuan" {
			continue
		}
		uLower := strings.ToLower(strings.TrimSpace(items[i].OfficialURL))
		mTrim := strings.TrimSpace(items[i].ModelID)
		mLower := strings.ToLower(mTrim)
		kTrim := strings.TrimSpace(items[i].APIKey)

		if uLower == "" {
			items[i].OfficialURL = TokenHubDefaultChatURL
			changed = true
		} else if strings.Contains(uLower, LegacyHunyuanHost) {
			isTokenHubModel := strings.HasPrefix(mLower, "hy") || mLower == "" || mLower == "hunyuan-turbos-latest"
			isTokenHubKey := kTrim == "" || strings.HasPrefix(kTrim, "sk-")
			if isTokenHubModel || isTokenHubKey {
				items[i].OfficialURL = TokenHubDefaultChatURL
				if mLower == "" || mLower == "hunyuan-turbos-latest" {
					items[i].ModelID = TokenHubDefaultModel
				}
				changed = true
			}
		}
	}
	return changed
}

func OpenVault(dataDir string) (*Vault, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	v := &Vault{
		configPath: filepath.Join(dataDir, "providers.vault.bin"),
	}
	if err := v.load(); err != nil || len(v.items) == 0 {
		v.items = DefaultProviders()
		_ = v.persistLocked()
	} else if MigrateLegacyHunyuanConfig(v.items) {
		_ = v.persistLocked()
	}
	return v, nil
}

func (v *Vault) List(maskSecrets bool) []protocol.ProviderConfig {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]protocol.ProviderConfig, len(v.items))
	copy(out, v.items)
	if maskSecrets {
		for i := range out {
			if len(out[i].APIKey) > 8 {
				out[i].APIKey = out[i].APIKey[:4] + "••••••••" + out[i].APIKey[len(out[i].APIKey)-4:]
			} else if out[i].APIKey != "" {
				out[i].APIKey = "••••••••"
			}
		}
	}
	return out
}

func (v *Vault) SaveAll(updated []protocol.ProviderConfig) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	existingByID := make(map[string]protocol.ProviderConfig)
	for _, it := range v.items {
		existingByID[it.ProviderID] = it
	}
	defaultByID := make(map[string]protocol.ProviderConfig)
	for _, dp := range DefaultProviders() {
		defaultByID[dp.ProviderID] = dp
	}
	now := time.Now().UnixMilli()
	for i := range updated {
		prev, ok := existingByID[updated[i].ProviderID]
		if strings.Contains(updated[i].APIKey, "••••") && ok {
			updated[i].APIKey = prev.APIKey
		}
		if strings.TrimSpace(updated[i].OfficialURL) == "" {
			if ok && strings.TrimSpace(prev.OfficialURL) != "" {
				updated[i].OfficialURL = prev.OfficialURL
			} else if dp, dOk := defaultByID[updated[i].ProviderID]; dOk {
				updated[i].OfficialURL = dp.OfficialURL
			}
		}
		updated[i].TimeoutSec = protocol.NormalizeTimeoutSec(updated[i].TimeoutSec)
		updated[i].UpdatedAtMS = now
	}
	v.items = updated
	return v.persistLocked()
}

func (v *Vault) MergeRemoteProviders(remote []protocol.ProviderConfig, forceClone bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if forceClone && len(remote) > 0 {
		v.items = remote
		MigrateLegacyHunyuanConfig(v.items)
		return v.persistLocked()
	}

	byID := make(map[string]int)
	for i, it := range v.items {
		byID[it.ProviderID] = i
	}
	for _, rp := range remote {
		if idx, ok := byID[rp.ProviderID]; ok {
			if rp.UpdatedAtMS >= v.items[idx].UpdatedAtMS && rp.APIKey != "" {
				v.items[idx] = rp
			}
		} else {
			v.items = append(v.items, rp)
		}
	}
	MigrateLegacyHunyuanConfig(v.items)
	return v.persistLocked()
}

func (v *Vault) load() error {
	enc, err := os.ReadFile(v.configPath)
	if err != nil {
		return err
	}
	plain, err := unprotectBytes(v.configPath, enc)
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, &v.items)
}

func (v *Vault) persistLocked() error {
	plain, err := json.Marshal(v.items)
	if err != nil {
		return err
	}
	enc, err := protectBytes(v.configPath, plain)
	if err != nil {
		return err
	}
	return os.WriteFile(v.configPath, enc, 0o600)
}
