package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReviewTool(t *testing.T) {
	expiry := time.Now().UTC().Add(time.Minute)
	const link = "https://objects.example.test/private?sig=fake-fixture"
	const token = "example-review-token"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "nonadmin-secret-body", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET " + queuePath:
			if r.URL.Query().Get("status") != "needs_review" || r.URL.Query().Get("before") != "100" {
				t.Error("wrong review queue filters")
			}
			fmt.Fprint(w, `{"data":[{"id":19,"kind":"registration","submitted_at":"2026-12-15T08:00:00Z","ocr_expires_on":"2030-12-22","number":"raw-fixture-number","object_key":"private-key"}]}`)
		case "GET " + queuePath + "/19/image":
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"url": link, "expires_at": expiry}})
		case "POST " + queuePath + "/19/reject":
			var decision map[string]string
			if err := json.NewDecoder(r.Body).Decode(&decision); err != nil || decision["reason_code"] != "unreadable" {
				t.Error("wrong decision")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected review route")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	var output bytes.Buffer
	client := server.Client()
	call := func(args ...string) {
		t.Helper()
		if err := run(args, server.URL, token, client, &output); err != nil {
			t.Fatal(err)
		}
	}
	call("list", "--before", "100")
	if s := output.String(); !strings.Contains(s, "19\tregistration") || strings.Contains(s, "raw-fixture-number") || strings.Contains(s, "private-key") {
		t.Fatal("unexpected queue output")
	}
	path := filepath.Join(t.TempDir(), "download.url")
	call("image", "--id", "19", "--out", path)
	saved, err := os.ReadFile(path)
	if err != nil || string(saved) != link+"\n" {
		t.Fatal("download credential was not written")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("download credential permissions are not private")
	}
	if err := run([]string{"image", "--id", "19", "--out", path}, server.URL, token, client, &output); err == nil {
		t.Fatal("existing link file was overwritten")
	}
	call("reject", "--id", "19", "--reason", "unreadable")
	err = run([]string{"list"}, server.URL, "not-allowed", client, &output)
	if err == nil || err.Error() != "review API returned HTTP 403" {
		t.Fatal("non-admin response was not handled privately")
	}
	if strings.Contains(output.String(), link) || strings.Contains(output.String(), token) {
		t.Fatal("tool output exposed a credential")
	}
}

func TestDecisionDryRun(t *testing.T) {
	var output bytes.Buffer
	args := []string{"approve", "--id", "19", "--reason", "verified", "--expires-on", "2030-12-22", "--dry-run"}
	if err := run(args, "", "", nil, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Dry run: approve document 19 with reason verified") {
		t.Fatal("dry run did not confirm the decision")
	}
	args[4] = "other"
	if err := run(args, "", "", nil, &output); err == nil {
		t.Fatal("dry run accepted an invalid approval reason")
	}
}
