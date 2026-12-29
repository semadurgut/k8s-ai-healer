package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	defaultGeminiModel = "gemini-3.5-flash-lite"
	maxRCALength       = 600
)

type geminiRequest struct {
	Contents []geminiContent `json:"contents"`
}

type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

// analyzeRootCause sends collected pod diagnostics to the Gemini REST API.
// If GEMINI_API_KEY is not configured, it falls back to deterministic heuristic analysis.
func analyzeRootCause(ctx context.Context, model, podName, diagnostics string) (string, error) {
	apiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if apiKey == "" {
		return heuristicRCA(podName, diagnostics), nil
	}

	if strings.TrimSpace(model) == "" {
		model = defaultGeminiModel
	}

	prompt := fmt.Sprintf(
		"You are a Kubernetes SRE assistant. Analyze the following pod diagnostics and respond in at most 2 concise plain-text sentences: "+
			"Sentence 1: exact root cause. Sentence 2: recommended permanent fix.\n\n%s",
		diagnostics,
	)

	reqPayload := geminiRequest{
		Contents: []geminiContent{
			{
				Parts: []geminiPart{{Text: prompt}},
			},
		},
	}

	bodyBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return "", fmt.Errorf("marshal llm request: %w", err)
	}

	endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent", model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("create llm request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	httpClient := &http.Client{Timeout: 20 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call gemini api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 32768))
	if err != nil {
		return "", fmt.Errorf("read llm response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemini api returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed geminiResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("unmarshal llm response: %w", err)
	}

	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini api returned empty candidates")
	}

	summary := strings.TrimSpace(parsed.Candidates[0].Content.Parts[0].Text)
	return truncateString(summary, maxRCALength), nil
}

// heuristicRCA provides a deterministic fallback diagnosis when no LLM API key is set or the API is unreachable.
func heuristicRCA(podName, diagnostics string) string {
	lower := strings.ToLower(diagnostics)

	switch {
	case strings.Contains(lower, "oomkilled") || strings.Contains(lower, "exitcode=137"):
		return fmt.Sprintf("[Heuristic RCA] Pod %s was terminated due to OOMKilled (ExitCode 137). Increase container memory limits or investigate memory leaks.", podName)
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "dial tcp"):
		return fmt.Sprintf("[Heuristic RCA] Pod %s failed due to an unreachable upstream service (connection refused). Verify dependent service availability, DNS, and NetworkPolicies.", podName)
	case strings.Contains(lower, "imagepullbackoff") || strings.Contains(lower, "errimagepull"):
		return fmt.Sprintf("[Heuristic RCA] Pod %s cannot pull its container image. Verify image name, tag, and registry imagePullSecrets.", podName)
	case strings.Contains(lower, "panic:") || strings.Contains(lower, "segmentation fault"):
		return fmt.Sprintf("[Heuristic RCA] Pod %s crashed due to an unhandled runtime panic or fatal exception. Inspect the stack trace in container logs and patch the application bug.", podName)
	case strings.Contains(lower, "exitcode=1") || strings.Contains(lower, "crashloopbackoff"):
		return fmt.Sprintf("[Heuristic RCA] Pod %s entered CrashLoopBackOff with a non-zero exit code. Check startup configuration, environment variables, and application error logs.", podName)
	default:
		return fmt.Sprintf("[Heuristic RCA] Pod %s exceeded the restart threshold. Review container logs and pod events for transient or configuration faults.", podName)
	}
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
