package write

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLLMClientAndGroundingRefusal(t *testing.T) {
	rec := fakeRecord()
	userJSON, err := BuildUserJSON(rec)
	if err != nil {
		t.Fatal(err)
	}

	var gotReq chatRequest
	var gotAuth string
	responseMode := "clean"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen2.5:7b-instruct"}]}`))
		case "/v1/chat/completions":
			if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			switch responseMode {
			case "500":
				w.WriteHeader(http.StatusInternalServerError)
				return
			case "empty":
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""}}]}`))
				return
			case "timeout":
				time.Sleep(150 * time.Millisecond)
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"late"}}]}`))
				return
			case "invented":
				content := "Subject: Fake Dental Studio and \"best dentist in Indiranagar\"\n\nHi,\n\nI asked ChatGPT for the best dentist in Indiranagar. Fake Dental Studio missed 42% of searches on https://fake-dental.example.com/services.\n\nVishal Patil\n\n" + UnsubscribeLine
				resp := map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": content}}}}
				_ = json.NewEncoder(w).Encode(resp)
				return
			default:
				content := "Subject: Fake Dental Studio and \"best dentist in Indiranagar\"\n\nHi,\n\nI asked ChatGPT and Perplexity for the best dentist in Indiranagar. Smile Care and 32 Pearls came up. Fake Dental Studio did not.\n\nThe reason is on your site: https://fake-dental.example.com/services. the services page never names Indiranagar or implants.\n\nVishal Patil\n\n" + UnsubscribeLine
				resp := map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": content}}}}
				_ = json.NewEncoder(w).Encode(resp)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewLLMClient(srv.URL+"/v1", "qwen2.5:7b-instruct", "", 10)
	if err := client.CheckModel(context.Background()); err != nil {
		t.Fatalf("CheckModel failed: %v", err)
	}
	if gotAuth != "" {
		t.Fatalf("expected no Authorization header when key is empty, got %q", gotAuth)
	}

	raw, err := client.Complete(context.Background(), userJSON)
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if gotReq.Model != "qwen2.5:7b-instruct" {
		t.Fatalf("model mismatch: %q", gotReq.Model)
	}
	if gotReq.Stream != false {
		t.Fatal("expected stream: false")
	}
	if len(gotReq.Messages) != 2 || gotReq.Messages[0].Content != systemPrompt {
		t.Fatal("systemPrompt was not sent byte-for-byte")
	}
	if _, _, err := CheckAndNormalize(raw, rec, false); err != nil {
		t.Fatalf("clean LLM draft failed CheckAndNormalize: %v", err)
	}

	// 500 error -> refusal
	responseMode = "500"
	if _, err := client.Complete(context.Background(), userJSON); err == nil || !strings.Contains(err.Error(), "returned 500") {
		t.Fatalf("expected 500 refusal, got: %v", err)
	}

	// Empty content -> refusal
	responseMode = "empty"
	if _, err := client.Complete(context.Background(), userJSON); err == nil || !strings.Contains(err.Error(), "returned nothing") {
		t.Fatalf("expected empty content refusal, got: %v", err)
	}

	// Timeout -> refusal
	responseMode = "timeout"
	fastClient := NewLLMClient(srv.URL+"/v1", "qwen2.5:7b-instruct", "", 10)
	fastClient.HTTP.Timeout = 40 * time.Millisecond
	if _, err := fastClient.Complete(context.Background(), userJSON); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("expected timeout refusal, got: %v", err)
	}

	// Invented number -> refused by grounding check
	responseMode = "invented"
	badRaw, err := client.Complete(context.Background(), userJSON)
	if err != nil {
		t.Fatalf("Complete(invented) failed: %v", err)
	}
	if _, gRes, err := CheckAndNormalize(badRaw, rec, false); err == nil || gRes.OK || !strings.Contains(err.Error(), "42%") {
		t.Fatalf("expected grounding refusal naming 42%%, got err=%v gRes=%+v", err, gRes)
	}
}
