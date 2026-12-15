package webserver

import (
	"bufio"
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

type AIConfig struct {
	Provider             string `json:"provider"`
	Model                string `json:"model"`
	APIKey               string `json:"api_key"`
	RequireHumanApproval bool   `json:"require_human_approval"`
}

type AIAttachment struct {
	Name        string `json:"name"`
	MimeType    string `json:"mime_type"`
	DataBase64  string `json:"data_base64,omitempty"`
	TextContent string `json:"text_content,omitempty"`
}

type AIModelInfo struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

type AIProposal struct {
	ID             int64  `json:"id"`
	CreatedAt      string `json:"created_at"`
	TriggerType    string `json:"trigger_type"`
	TargetName     string `json:"target_name"`
	Status         string `json:"status"`
	Question       string `json:"question"`
	Explanation    string `json:"explanation"`
	ProposedSource string `json:"proposed_source"`
	SandboxOK      bool   `json:"sandbox_ok"`
	SandboxDetail  string `json:"sandbox_detail"`
}

func loadAIConfig() AIConfig {
	wd, _ := os.Getwd()
	cfg := AIConfig{Provider: "gemini", Model: "gemini-3.5-flash-lite", RequireHumanApproval: true}
	if b, err := os.ReadFile(filepath.Join(wd, "ai_config.json")); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if envK := os.Getenv("GEMINI_API_KEY"); envK != "" && (cfg.APIKey == "" || strings.HasPrefix(cfg.APIKey, "INSERISCI_")) {
		cfg.APIKey = envK
	}
	return cfg
}

func saveAIConfig(cfg AIConfig) error {
	wd, _ := os.Getwd()
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return os.WriteFile(filepath.Join(wd, "ai_config.json"), b, 0644)
}

func ListGeminiModels(apiKey string) ([]AIModelInfo, error) {
	if apiKey == "" || strings.HasPrefix(apiKey, "INSERISCI_") {
		return nil, errors.New("API key non configurata")
	}
	u := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models?key=%s&pageSize=100", apiKey)
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var data struct {
		Models []struct {
			Name                       string   `json:"name"`
			DisplayName                string   `json:"displayName"`
			SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	var out []AIModelInfo
	for _, m := range data.Models {
		canGen := false
		for _, sm := range m.SupportedGenerationMethods {
			if sm == "generateContent" {
				canGen = true
				break
			}
		}
		if !canGen {
			continue
		}
		id := strings.TrimPrefix(m.Name, "models/")
		low := strings.ToLower(id)
		if !strings.Contains(low, "gemini") {
			continue
		}
		skip := false
		for _, bad := range []string{"-tts", "-image", "transcribe", "robotics", "computer-use", "nano-banana", "embedding", "aqa"} {
			if strings.Contains(low, bad) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		dn := m.DisplayName
		if dn == "" {
			dn = id
		}
		if strings.Contains(low, "flash") {
			dn = "⚡ " + dn
		}
		out = append(out, AIModelInfo{ID: id, DisplayName: dn})
	}
	return out, nil
}

func generateGeminiStream(ctx context.Context, apiKey, model, sysPrompt, userPrompt string, attachments []AIAttachment, onProgress func(stage, detail, preview string, chars int)) (string, error) {
	if apiKey == "" || strings.HasPrefix(apiKey, "INSERISCI_") {
		return "", errors.New("API Key Google Gemini non configurata: clicca 🔑 nel chatbot per impostarla")
	}
	model = strings.TrimPrefix(model, "models/")
	if model == "" {
		model = "gemini-3.5-flash-lite"
	}
	if onProgress != nil {
		onProgress("thinking", fmt.Sprintf("Invio prompt a %s (streaming)...", model), "", 0)
	}
	u := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:streamGenerateContent?alt=sse&key=%s", model, apiKey)
	parts := []map[string]any{}
	var extra strings.Builder
	for _, att := range attachments {
		if att.TextContent != "" {
			extra.WriteString("\n\n=== FILE ALLEGATO: " + att.Name + " ===\n" + att.TextContent + "\n")
		} else if att.DataBase64 != "" {
			mt := att.MimeType
			if mt == "" {
				mt = "image/png"
			}
			parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": mt, "data": att.DataBase64}})
		}
	}
	parts = append(parts, map[string]any{"text": userPrompt + extra.String()})
	reqBody := map[string]any{
		"system_instruction": map[string]any{"parts": []map[string]string{{"text": sysPrompt}}},
		"contents":           []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig":   map[string]any{"temperature": 0.2, "responseMimeType": "application/json"},
	}
	jb, _ := json.Marshal(reqBody)
	reqCtx, cancel := context.WithTimeout(ctx, 300*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, u, bytes.NewReader(jb))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	resp, err := (&http.Client{Timeout: 300 * time.Second}).Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		return "", fmt.Errorf("Gemini HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var full strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	lastRep := time.Now()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text    string `json:"text"`
						Thought bool   `json:"thought"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			continue
		}
		for _, c := range chunk.Candidates {
			for _, pt := range c.Content.Parts {
				if pt.Thought {
					if onProgress != nil && time.Since(lastRep) > 500*time.Millisecond {
						snip := strings.TrimSpace(pt.Text)
						if len(snip) > 140 {
							snip = snip[len(snip)-140:]
						}
						onProgress("thinking", fmt.Sprintf("%s sta ragionando...", model), snip, full.Len())
						lastRep = time.Now()
					}
					continue
				}
				if pt.Text != "" {
					full.WriteString(pt.Text)
					if onProgress != nil && time.Since(lastRep) > 250*time.Millisecond {
						cur := full.String()
						snip := cur
						if len(snip) > 220 {
							snip = "..." + snip[len(snip)-220:]
						}
						onProgress("generating", fmt.Sprintf("Generazione codice .dens (%d caratteri)...", len(cur)), snip, len(cur))
						lastRep = time.Now()
					}
				}
			}
		}
	}
	res := strings.TrimSpace(full.String())
	if strings.HasPrefix(res, "```") {
		res = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(res, "```json"), "```"), "```"))
	}
	if res == "" {
		return "", errors.New("Risposta Gemini vuota")
	}
	return res, nil
}

func (s *DensServer) askAIStream(ctx context.Context, trigger, prompt, targetName, modelOverride string, atts []AIAttachment, errEntry *ErrorLogEntry, onProgress func(stage, detail, preview string, chars int)) (*AIProposal, error) {
	rep := func(st, det, pv string, ch int) {
		if onProgress != nil {
			onProgress(st, det, pv, ch)
		}
	}
	rep("context", "Caricamento manuale DENS_AI_MANUAL.md e contesto app...", "", 0)
	cfg := loadAIConfig()
	mdl := cfg.Model
	if strings.TrimSpace(modelOverride) != "" {
		mdl = strings.TrimSpace(modelOverride)
	}
	wd, _ := os.Getwd()
	manualBytes, _ := os.ReadFile(filepath.Join(wd, "docs", "DENS_AI_MANUAL.md"))
	existingSrc := ""
	resolvedFile := targetName
	if targetName != "" {
		s.mu.RLock()
		if mod, ok := s.modules[targetName]; ok {
			resolvedFile = mod.FileName
			existingSrc = mod.Source
		}
		s.mu.RUnlock()
	}

	sysPrompt := `Sei il Copilot AI onnipresente di Dens Server (.dens).
Crei e modifichi WebApp full-stack in linguaggio Dens (.dens) seguendo RIGOROSAMENTE DENS_AI_MANUAL.md (newline unico terminatore, zero indentazione, zero righe vuote, solo ASCII).
Rispondi ESCLUSIVAMENTE con un oggetto JSON valido:
{
  "target_name": "nome_file.dens",
  "needs_human_input": false,
  "question": "",
  "explanation": "Spiegazione concisa in italiano",
  "proposed_source": "Codice .dens completo valido con M, APP, T/FSM, CRUD/ROUTE e VERIFY"
}`
	var sb strings.Builder
	sb.WriteString("=== MANUALE DENS ===\n")
	sb.Write(manualBytes)
	if existingSrc != "" {
		sb.WriteString("\n=== APP CORRENTE (" + resolvedFile + ") ===\n" + existingSrc)
	}
	if errEntry != nil {
		ej, _ := json.Marshal(errEntry)
		sb.WriteString("\n=== ERRORE DAI LOG ===\n" + string(ej))
	}
	sb.WriteString("\n=== RICHIESTA UTENTE ===\n" + prompt)

	raw, err := generateGeminiStream(ctx, cfg.APIKey, mdl, sysPrompt, sb.String(), atts, rep)
	if err != nil {
		return nil, err
	}
	type aiOut struct {
		TargetName      string `json:"target_name"`
		NeedsHumanInput bool   `json:"needs_human_input"`
		Question        string `json:"question"`
		Explanation     string `json:"explanation"`
		ProposedSource  string `json:"proposed_source"`
	}
	var out aiOut
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("JSON AI non valido: %v", err)
	}
	if out.TargetName == "" {
		out.TargetName = resolvedFile
	}
	if out.TargetName != "" && !strings.HasSuffix(out.TargetName, ".dens") {
		out.TargetName += ".dens"
	}

	rep("sandbox", "Verifica Security Gate + SQLite Sandbox VERIFY su "+out.TargetName+"...", "", len(raw))
	sbOK, sbDet := s.sandboxVerify(out.ProposedSource, out.TargetName)
	if !sbOK && strings.TrimSpace(out.ProposedSource) != "" && !out.NeedsHumanInput {
		rep("retry", "Sandbox WARN ("+sbDet+") -> Auto-correzione...", "", len(raw))
		retryP := sb.String() + "\n=== CODICE PRECEDENTE FALLITO ===\n" + out.ProposedSource + "\n=== ERRORE ===\n" + sbDet + "\nCorreggi e restituisci il JSON valido."
		if raw2, err2 := generateGeminiStream(ctx, cfg.APIKey, mdl, sysPrompt, retryP, atts, rep); err2 == nil {
			var out2 aiOut
			if json.Unmarshal([]byte(raw2), &out2) == nil && strings.TrimSpace(out2.ProposedSource) != "" {
				if out2.TargetName == "" {
					out2.TargetName = out.TargetName
				}
				rep("sandbox", "Ri-verifica Sandbox dopo auto-correzione...", "", len(raw2))
				sbOK, sbDet = s.sandboxVerify(out2.ProposedSource, out2.TargetName)
				out = out2
			}
		}
	}

	status := "PENDING_APPROVAL"
	if out.NeedsHumanInput || strings.TrimSpace(out.Question) != "" {
		status = "NEEDS_HUMAN_INPUT"
	}
	prop := &AIProposal{
		CreatedAt: time.Now().UTC().Format(time.RFC3339), TriggerType: trigger, TargetName: out.TargetName,
		Status: status, Question: out.Question, Explanation: out.Explanation, ProposedSource: out.ProposedSource,
		SandboxOK: sbOK, SandboxDetail: sbDet,
	}
	s.saveProposal(prop)
	rep("done", "Proposta pronta!", "", len(out.ProposedSource))
	return prop, nil
}
