package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const queuePath = "/admin/driver-documents"

type queueItem struct {
	ID          uint64    `json:"id"`
	Kind        string    `json:"kind"`
	SubmittedAt time.Time `json:"submitted_at"`
	OCRExpiry   string    `json:"ocr_expires_on,omitempty"`
}

func main() {
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	if err := run(os.Args[1:], os.Getenv("MRIDE_REVIEW_API"), os.Getenv("MRIDE_REVIEW_TOKEN"), client, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, origin, token string, client *http.Client, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: driver-review list [--before ID] | image --id ID --out FILE | approve|reject --id ID --reason CODE [--expires-on YYYY-MM-DD] [--dry-run]")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var id, before uint64
	var path, reason, expiry string
	var dryRun bool
	switch args[0] {
	case "list":
		flags.Uint64Var(&before, "before", 0, "")
	case "image":
		flags.Uint64Var(&id, "id", 0, "")
		flags.StringVar(&path, "out", "", "")
	case "approve", "reject":
		flags.Uint64Var(&id, "id", 0, "")
		flags.StringVar(&reason, "reason", "", "")
		flags.BoolVar(&dryRun, "dry-run", false, "")
		if args[0] == "approve" {
			flags.StringVar(&expiry, "expires-on", "", "")
		}
	default:
		return errors.New("use list, image, approve, or reject")
	}
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return errors.New("invalid command arguments")
	}
	if args[0] != "list" && id == 0 {
		return errors.New("--id must be a positive document ID")
	}
	if args[0] == "image" && path == "" {
		return errors.New("--out must name a new private file")
	}
	if args[0] == "approve" || args[0] == "reject" {
		if !validReason(args[0], reason) {
			return errors.New("--reason must be a supported reason code for this decision")
		}
		if expiry != "" {
			if _, err := time.Parse(time.DateOnly, expiry); err != nil {
				return errors.New("--expires-on must be YYYY-MM-DD")
			}
		}
		if dryRun {
			_, err := fmt.Fprintf(out, "Dry run: %s document %d with reason %s\n", args[0], id, reason)
			return err
		}
	}

	base, err := url.Parse(origin)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil ||
		base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return errors.New("MRIDE_REVIEW_API must be an HTTPS origin")
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return errors.New("set MRIDE_REVIEW_TOKEN to the operator access token")
	}
	base.Path = queuePath
	if args[0] == "list" {
		query := url.Values{"status": {"needs_review"}}
		if before != 0 {
			query.Set("before", strconv.FormatUint(before, 10))
		}
		base.RawQuery = query.Encode()
		var response struct {
			Data []queueItem `json:"data"`
		}
		if err := request(client, base, token, http.MethodGet, nil, &response); err != nil {
			return err
		}
		for _, item := range response.Data {
			switch item.Kind {
			case "driving_licence", "registration", "insurance":
			default:
				item.Kind = "unknown"
			}
			if _, err := time.Parse(time.DateOnly, item.OCRExpiry); err != nil {
				item.OCRExpiry = ""
			}
			if _, err := fmt.Fprintf(out, "%d\t%s\t%s\t%s\n", item.ID, item.Kind, item.SubmittedAt.UTC().Format(time.RFC3339), item.OCRExpiry); err != nil {
				return err
			}
		}
		return nil
	}
	base.Path += "/" + strconv.FormatUint(id, 10) + "/" + args[0]
	if args[0] == "image" {
		var response struct {
			Data struct {
				URL       string    `json:"url"`
				ExpiresAt time.Time `json:"expires_at"`
			} `json:"data"`
		}
		if err := request(client, base, token, http.MethodGet, nil, &response); err != nil {
			return err
		}
		link, err := url.Parse(response.Data.URL)
		if err != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil ||
			strings.ContainsAny(response.Data.URL, "\r\n\t\"\\") || !response.Data.ExpiresAt.After(time.Now()) {
			return errors.New("server returned an invalid or expired download link")
		}
		if err := saveLink(path, response.Data.URL); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Saved private download link. Expires %s.\n", response.Data.ExpiresAt.UTC().Format(time.RFC3339))
		return err
	}

	payload, err := json.Marshal(struct {
		Reason string `json:"reason_code"`
		Expiry string `json:"expires_on,omitempty"`
	}{reason, expiry})
	if err != nil {
		return err
	}
	if err := request(client, base, token, http.MethodPost, payload, nil); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Decision recorded.")
	return err
}

func validReason(action, reason string) bool {
	if action == "approve" {
		return reason == "verified"
	}
	switch reason {
	case "unreadable", "expired", "mismatch", "duplicate", "invalid_document", "other":
		return true
	}
	return false
}

func request(client *http.Client, endpoint *url.URL, token, method string, body []byte, result any) error {
	req, err := http.NewRequest(method, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return errors.New("could not prepare review request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("review request failed; check API connectivity")
	}
	defer resp.Body.Close()
	if result == nil && resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if result == nil || resp.StatusCode != http.StatusOK {
		return fmt.Errorf("review API returned HTTP %d", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result) != nil {
		return errors.New("review API returned invalid data")
	}
	return nil
}

func saveLink(path, link string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("could not create a new private link file")
	}
	_, writeErr := fmt.Fprintln(file, link)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		return errors.New("could not save the private download link")
	}
	return nil
}
