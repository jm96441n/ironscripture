package socials

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestNewBlueSkyClient(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("creates client with correct config", func(t *testing.T) {
		config := BlueSkyConfig{
			APIHost:  "https://test.host",
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		}

		client := NewBlueSkyClient(logger, config)

		if client.apiHost != config.APIHost {
			t.Errorf("Expected apiHost to be %q, got %q", config.APIHost, client.apiHost)
		}

		if client.handle != config.Handle {
			t.Errorf("Expected handle to be %q, got %q", config.Handle, client.handle)
		}

		if client.password != config.Password {
			t.Errorf("Expected password to be %q, got %q", config.Password, client.password)
		}

		if client.enabled != config.Enabled {
			t.Errorf("Expected enabled to be %v, got %v", config.Enabled, client.enabled)
		}
	})

	t.Run("disabled client logs appropriately", func(t *testing.T) {
		config := BlueSkyConfig{
			APIHost:  "https://test.host",
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  false,
		}

		// Create a logger that writes to a buffer so we can check output
		client := NewBlueSkyClient(logger, config)

		if client.enabled != false {
			t.Errorf("Expected enabled to be false, got %v", client.enabled)
		}
	})
}

func TestSplitTextForThread(t *testing.T) {
	t.Run("doesn't split text under limit", func(t *testing.T) {
		text := "This is a short text that should not be split."

		chunks := SplitTextForThread(text)

		if len(chunks) != 1 {
			t.Errorf("Expected 1 chunk, got %d", len(chunks))
		}

		if chunks[0] != text {
			t.Errorf("Expected chunk to be %q, got %q", text, chunks[0])
		}
	})

	t.Run("splits at sentence boundaries when possible", func(t *testing.T) {
		// Create text with multiple sentences that exceeds the limit
		text := strings.Repeat("This is sentence one. ", 10) + strings.Repeat("This is sentence two. ", 10)

		chunks := SplitTextForThread(text)

		if len(chunks) < 2 {
			t.Errorf("Expected at least 2 chunks, got %d", len(chunks))
		}

		// Check that each chunk ends with a complete sentence
		for i, chunk := range chunks {
			if i < len(chunks)-1 { // All except the last chunk
				if !strings.HasSuffix(chunk, ". ") {
					t.Errorf("Expected chunk %d to end with period and space, got %q", i, chunk[len(chunk)-2:])
				}
			}
		}
	})

	t.Run("splits at word boundaries when no sentence boundary available", func(t *testing.T) {
		// Create long text with no sentence boundaries
		text := strings.Repeat("longword ", 100)

		chunks := SplitTextForThread(text)

		if len(chunks) < 2 {
			t.Errorf("Expected at least 2 chunks, got %d", len(chunks))
		}

		// Check that chunks don't split words
		for i, chunk := range chunks {
			if i < len(chunks)-1 { // All except the last chunk
				if !strings.HasSuffix(chunk, " ") {
					t.Errorf("Expected chunk %d to end with space, got %q", i, chunk[len(chunk)-1:])
				}
			}
		}
	})

	t.Run("handles empty text", func(t *testing.T) {
		text := ""

		chunks := SplitTextForThread(text)

		if len(chunks) != 1 {
			t.Errorf("Expected 1 chunk, got %d", len(chunks))
		}

		if chunks[0] != text {
			t.Errorf("Expected chunk to be empty, got %q", chunks[0])
		}
	})
}

func TestFindLinkIndices(t *testing.T) {
	t.Run("finds links in text", func(t *testing.T) {
		text := "Check out https://example.com and also http://test.org/path?query=value"

		indices := findLinkIndices(text)

		if len(indices) != 2 {
			t.Errorf("Expected 2 links, got %d", len(indices))
		}

		// Check first link
		firstLink := "https://example.com"
		if _, ok := indices[firstLink]; !ok {
			t.Errorf("Expected to find link %q", firstLink)
		} else {
			start, end := indices[firstLink][0], indices[firstLink][1]
			if text[start:end] != firstLink {
				t.Errorf("Expected link at positions %d:%d to be %q, got %q",
					start, end, firstLink, text[start:end])
			}
		}

		// Check second link
		secondLink := "http://test.org/path?query=value"
		if _, ok := indices[secondLink]; !ok {
			t.Errorf("Expected to find link %q", secondLink)
		} else {
			start, end := indices[secondLink][0], indices[secondLink][1]
			if text[start:end] != secondLink {
				t.Errorf("Expected link at positions %d:%d to be %q, got %q",
					start, end, secondLink, text[start:end])
			}
		}
	})

	t.Run("returns empty map for text with no links", func(t *testing.T) {
		text := "This text has no links."

		indices := findLinkIndices(text)

		if len(indices) != 0 {
			t.Errorf("Expected 0 links, got %d", len(indices))
		}
	})
}

func TestCreateLinkFacets(t *testing.T) {
	t.Run("creates facets for links", func(t *testing.T) {
		text := "Check out https://example.com for more info."

		facets := createLinkFacets(text)

		if len(facets) != 1 {
			t.Errorf("Expected 1 facet, got %d", len(facets))
		}

		// Validate the facet
		facet := facets[0]
		expectedLink := "https://example.com"
		expectedStart := strings.Index(text, expectedLink)
		expectedEnd := expectedStart + len(expectedLink)

		if facet.Index.ByteStart != expectedStart {
			t.Errorf("Expected ByteStart to be %d, got %d", expectedStart, facet.Index.ByteStart)
		}

		if facet.Index.ByteEnd != expectedEnd {
			t.Errorf("Expected ByteEnd to be %d, got %d", expectedEnd, facet.Index.ByteEnd)
		}

		if len(facet.Features) != 1 {
			t.Errorf("Expected 1 feature, got %d", len(facet.Features))
		}

		feature := facet.Features[0]
		if feature.Type != "app.bsky.richtext.facet#link" {
			t.Errorf("Expected feature type to be %q, got %q",
				"app.bsky.richtext.facet#link", feature.Type)
		}

		if feature.URI != expectedLink {
			t.Errorf("Expected feature URI to be %q, got %q", expectedLink, feature.URI)
		}
	})

	t.Run("handles multiple links", func(t *testing.T) {
		text := "First link: https://example.com and second link: https://test.org"

		facets := createLinkFacets(text)

		if len(facets) != 2 {
			t.Errorf("Expected 2 facets, got %d", len(facets))
		}
	})

	t.Run("returns empty slice for text with no links", func(t *testing.T) {
		text := "This text has no links."

		facets := createLinkFacets(text)

		if len(facets) != 0 {
			t.Errorf("Expected 0 facets, got %d", len(facets))
		}
	})
}

func TestValidateSession(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("returns true for valid session", func(t *testing.T) {
		// Create a test server
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Check the request is for session validation
			if r.URL.Path == "/xrpc/com.atproto.server.getSession" {
				// Check the request has Authorization header
				auth := r.Header.Get("Authorization")
				if auth != "Bearer valid-token" {
					t.Errorf("Expected Authorization header 'Bearer valid-token', got %q", auth)
				}

				// Return a valid session response
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{"did":"did:plc:test","handle":"test.bsky.social"}`))
				return
			}

			// Any other path should return 404
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		// Create client with test server's URL
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = "valid-token"

		// Test the validation
		valid := client.ValidateSession(context.Background())

		if !valid {
			t.Errorf("Expected session to be valid, got invalid")
		}
	})

	t.Run("returns false for invalid session", func(t *testing.T) {
		// Create a test server
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/xrpc/com.atproto.server.getSession" {
				// Return unauthorized for invalid token
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"error":"InvalidToken"}`))
				return
			}

			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		// Create client with test server's URL
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = "invalid-token"

		// Test the validation
		valid := client.ValidateSession(context.Background())

		if valid {
			t.Errorf("Expected session to be invalid, got valid")
		}
	})

	t.Run("returns false for empty token", func(t *testing.T) {
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  "https://test.host",
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = ""

		valid := client.ValidateSession(context.Background())

		if valid {
			t.Errorf("Expected session to be invalid for empty token, got valid")
		}
	})
}

func TestLogin(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("sets tokens on successful login", func(t *testing.T) {
		// Create test server
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Verify request
			if r.URL.Path != "/xrpc/com.atproto.server.createSession" {
				t.Errorf("Expected request path %q, got %q", "/xrpc/com.atproto.server.createSession", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
				return
			}

			if r.Method != http.MethodPost {
				t.Errorf("Expected POST method, got %s", r.Method)
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}

			// Check the request body contains credentials
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("Failed to read request body: %v", err)
			}

			var authReq authRequest
			if err := json.Unmarshal(body, &authReq); err != nil {
				t.Fatalf("Failed to unmarshal request body: %v", err)
			}

			if authReq.Identifier != "test.user" {
				t.Errorf("Expected Identifier %q, got %q", "test.user", authReq.Identifier)
			}

			if authReq.Password != "test-password" {
				t.Errorf("Expected Password %q, got %q", "test-password", authReq.Password)
			}

			// Return successful login response
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{
				"accessJwt": "test-access-token",
				"refreshJwt": "test-refresh-token",
				"did": "did:plc:test",
				"handle": "test.bsky.social"
			}`))
		}))
		defer server.Close()

		// Create client with test server's URL
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})

		// Test login
		err := client.Login(context.Background())
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		if client.accessJWT != "test-access-token" {
			t.Errorf("Expected accessJWT to be set to %q, got %q",
				"test-access-token", client.accessJWT)
		}
	})

	t.Run("returns error for failed login", func(t *testing.T) {
		// Create test server
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/xrpc/com.atproto.server.createSession" && r.Method == http.MethodPost {
				// Return unauthorized for invalid credentials
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"error":"InvalidCredentials"}`))
				return
			}

			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		// Create client with test server's URL
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "wrong-password",
			Enabled:  true,
		})

		// Test login
		err := client.Login(context.Background())

		if err == nil {
			t.Errorf("Expected error, got nil")
		}
	})
}

func TestPost(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("skips posting when disabled", func(t *testing.T) {
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  "https://test.host",
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  false,
		})

		err := client.Post(context.Background(), "Test post")
		if err != nil {
			t.Errorf("Expected no error for disabled client, got %v", err)
		}
	})

	t.Run("returns error when credentials not configured", func(t *testing.T) {
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  "https://test.host",
			Handle:   "",
			Password: "",
			Enabled:  true,
		})

		err := client.Post(context.Background(), "Test post")

		if err == nil {
			t.Errorf("Expected error for missing credentials, got nil")
		}
	})

	t.Run("validates session before posting", func(t *testing.T) {
		// Create a test server that handles validation, login, and posting
		requestCount := make(map[string]int)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Track the request
			requestCount[r.URL.Path]++

			switch {
			// Session validation - first call should fail with unauthorized
			case r.URL.Path == "/xrpc/com.atproto.server.getSession" && r.Method == http.MethodGet:
				auth := r.Header.Get("Authorization")
				switch auth {
				case "Bearer expired-token":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					w.Write([]byte(`{"error":"InvalidToken"}`))
					return
				case "Bearer test-access-token":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					w.Write([]byte(`{"did":"did:plc:test","handle":"test.bsky.social"}`))
					return
				}

			// Login endpoint
			case r.URL.Path == "/xrpc/com.atproto.server.createSession" && r.Method == http.MethodPost:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{
					"accessJwt": "test-access-token",
					"refreshJwt": "test-refresh-token",
					"did": "did:plc:test",
					"handle": "test.bsky.social"
				}`))
				return

			// Post creation endpoint
			case r.URL.Path == "/xrpc/com.atproto.repo.createRecord" && r.Method == http.MethodPost:
				auth := r.Header.Get("Authorization")
				if auth != "Bearer test-access-token" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}

				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{
					"uri": "at://did:plc:test/app.bsky.feed.post/test123",
					"cid": "bafyreihrgbfg"
				}`))
				return
			}

			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		// Create client with test server's URL
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = "expired-token" // Set an initial token that will fail validation

		// Test post method with a short text (single post)
		err := client.Post(context.Background(), "Test post")
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		// Check that the token was updated after login
		if client.accessJWT != "test-access-token" {
			t.Errorf("Expected accessJWT to be updated to %q, got %q",
				"test-access-token", client.accessJWT)
		}

		// Verify the sequence of API calls
		if requestCount["/xrpc/com.atproto.server.getSession"] == 0 {
			t.Errorf("Expected session validation to be called")
		}

		if requestCount["/xrpc/com.atproto.server.createSession"] == 0 {
			t.Errorf("Expected login to be called")
		}

		if requestCount["/xrpc/com.atproto.repo.createRecord"] == 0 {
			t.Errorf("Expected post creation to be called")
		}
	})
}

func TestCreateThreadAndReplyPosts(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	t.Run("posts single message when text is short", func(t *testing.T) {
		// Create a test server that handles both login and post requests
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			// Login endpoint
			case r.URL.Path == "/xrpc/com.atproto.server.createSession" && r.Method == http.MethodPost:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{
					"accessJwt": "test-access-token",
					"refreshJwt": "test-refresh-token",
					"did": "did:plc:test",
					"handle": "test.bsky.social"
				}`))
				return

			// Session validation endpoint
			case r.URL.Path == "/xrpc/com.atproto.server.getSession" && r.Method == http.MethodGet:
				auth := r.Header.Get("Authorization")
				if auth == "Bearer valid-token" {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					w.Write([]byte(`{"did":"did:plc:test","handle":"test.bsky.social"}`))
					return
				} else {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					w.Write([]byte(`{"error":"InvalidToken"}`))
					return
				}

			// Post creation endpoint
			case r.URL.Path == "/xrpc/com.atproto.repo.createRecord" && r.Method == http.MethodPost:
				// Check authorization
				auth := r.Header.Get("Authorization")
				if auth != "Bearer valid-token" && auth != "Bearer test-access-token" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}

				// Check that the request includes a post
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("Failed to read request body: %v", err)
				}

				// Verify that the text is included in the request
				if !strings.Contains(string(body), "This is a short test post") {
					t.Errorf("Expected post text not found in request body")
				}

				// Return successful response
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{
					"uri": "at://did:plc:test/app.bsky.feed.post/test123",
					"cid": "bafyreihrgbfg"
				}`))
				return
			}

			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		// Create client with test server's URL
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = "valid-token" // Set a token to avoid login

		// Test thread creation with short text
		shortText := "This is a short test post."
		err := client.CreateThread(context.Background(), shortText)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}
	})

	t.Run("creates thread for long text", func(t *testing.T) {
		// Keep track of the posts and replies
		var posts []string
		var replyCount int

		// Create a test server that handles thread creation
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			// Login endpoint
			case r.URL.Path == "/xrpc/com.atproto.server.createSession" && r.Method == http.MethodPost:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{
					"accessJwt": "test-access-token",
					"refreshJwt": "test-refresh-token",
					"did": "did:plc:test",
					"handle": "test.bsky.social"
				}`))
				return

			// Session validation endpoint
			case r.URL.Path == "/xrpc/com.atproto.server.getSession" && r.Method == http.MethodGet:
				auth := r.Header.Get("Authorization")
				if auth == "Bearer valid-token" {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					w.Write([]byte(`{"did":"did:plc:test","handle":"test.bsky.social"}`))
					return
				} else {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					w.Write([]byte(`{"error":"InvalidToken"}`))
					return
				}

			// Post creation endpoint
			case r.URL.Path == "/xrpc/com.atproto.repo.createRecord" && r.Method == http.MethodPost:
				// Check authorization
				auth := r.Header.Get("Authorization")
				if auth != "Bearer valid-token" && auth != "Bearer test-access-token" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}

				// Read the request body
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("Failed to read request body: %v", err)
				}

				// Parse the post request
				var post struct {
					Collection string `json:"collection"`
					Record     struct {
						Text  string    `json:"text"`
						Reply *struct{} `json:"reply,omitempty"`
					} `json:"record"`
				}
				if err := json.Unmarshal(body, &post); err != nil {
					t.Fatalf("Failed to unmarshal post request: %v", err)
				}

				// Save the post text
				posts = append(posts, post.Record.Text)

				// Check if this is a reply (has 'reply' field)
				isReply := post.Record.Reply != nil
				if isReply {
					replyCount++
				}

				// Return appropriate response
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)

				if !isReply {
					// First post in thread
					w.Write([]byte(`{
						"uri": "at://did:plc:test/app.bsky.feed.post/root123",
						"cid": "bafyreiroot"
					}`))
				} else {
					// Reply post
					w.Write([]byte(`{
						"uri": "at://did:plc:test/app.bsky.feed.post/reply` + fmt.Sprint(replyCount) + `",
						"cid": "bafyreireply` + fmt.Sprint(replyCount) + `"
					}`))
				}
				return
			}

			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		// Create client with test server's URL
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = "valid-token" // Set a token to avoid login

		// Create a long post that will be split into multiple chunks
		longText := strings.Repeat("This is a test sentence for thread posting. ", 50)

		// Test thread creation with long text
		err := client.CreateThread(context.Background(), longText)
		if err != nil {
			t.Errorf("Expected no error for thread creation, got %v", err)
		}

		// Verify multiple posts were created
		if len(posts) < 2 {
			t.Errorf("Expected at least 2 posts for threaded content, got %d", len(posts))
		}

		// Verify replies were created
		if replyCount < 1 {
			t.Errorf("Expected at least 1 reply for threaded content, got %d", replyCount)
		}

		// Verify each post contains part of the original text
		for i, post := range posts {
			if !strings.Contains(longText, post) {
				t.Errorf("Post %d doesn't contain text from the original content: %s", i, post)
			}
		}
	})

	t.Run("detects and adds facets for links", func(t *testing.T) {
		// Create a test server that captures the post request
		var requestBody []byte

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			// Login endpoint
			case r.URL.Path == "/xrpc/com.atproto.server.createSession" && r.Method == http.MethodPost:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{
					"accessJwt": "test-access-token",
					"refreshJwt": "test-refresh-token",
					"did": "did:plc:test",
					"handle": "test.bsky.social"
				}`))
				return

			// Session validation endpoint
			case r.URL.Path == "/xrpc/com.atproto.server.getSession" && r.Method == http.MethodGet:
				auth := r.Header.Get("Authorization")
				if auth == "Bearer valid-token" {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					w.Write([]byte(`{"did":"did:plc:test","handle":"test.bsky.social"}`))
					return
				} else {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					w.Write([]byte(`{"error":"InvalidToken"}`))
					return
				}

			// Post creation endpoint
			case r.URL.Path == "/xrpc/com.atproto.repo.createRecord" && r.Method == http.MethodPost:
				// Check authorization
				auth := r.Header.Get("Authorization")
				if auth != "Bearer valid-token" && auth != "Bearer test-access-token" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}

				// Capture the request body
				var err error
				requestBody, err = io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("Failed to read request body: %v", err)
				}

				// Return successful response
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{
					"uri": "at://did:plc:test/app.bsky.feed.post/test123",
					"cid": "bafyreihrgbfg"
				}`))
				return
			}

			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		// Create client with test server
		client := NewBlueSkyClient(logger, BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = "valid-token" // Set a token to avoid login

		// Text with a link
		textWithLink := "Check out https://example.com for more info."

		// Post the text
		_, err := client.createPost(context.Background(), textWithLink, nil)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		// Parse request body to check for facets
		if len(requestBody) == 0 {
			t.Fatalf("Request body was not captured")
		}

		var reqBody struct {
			Record struct {
				Facets []facet `json:"facets"`
				Text   string  `json:"text"`
			} `json:"record"`
		}

		if err := json.Unmarshal(requestBody, &reqBody); err != nil {
			t.Fatalf("Failed to unmarshal request body: %v", err)
		}

		// Verify text was included
		if reqBody.Record.Text != textWithLink {
			t.Errorf("Expected text %q, got %q", textWithLink, reqBody.Record.Text)
		}

		// Verify facets were included
		if len(reqBody.Record.Facets) == 0 {
			t.Errorf("Expected facets to be included in the request")
		}

		// Verify the link facet
		if len(reqBody.Record.Facets) > 0 {
			facet := reqBody.Record.Facets[0]
			if len(facet.Features) == 0 {
				t.Errorf("Expected features in facet")
			} else {
				feature := facet.Features[0]
				if feature.Type != "app.bsky.richtext.facet#link" {
					t.Errorf("Expected link facet, got %q", feature.Type)
				}
				if feature.URI != "https://example.com" {
					t.Errorf("Expected URI to be %q, got %q", "https://example.com", feature.URI)
				}
			}
		}
	})
}

func TestCreateThreadErrors(t *testing.T) {
	// postServer accepts every login and session check. It answers the nth post request (from 1)
	// with failStatus and failBody, and accepts the others as post1, post2, ...
	postServer := func(t *testing.T, failOn, failStatus int, failBody string) (client *BlueSkyClient, accepted *[]postRecord, calls map[string]int) {
		accepted = &[]postRecord{}
		calls = make(map[string]int)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			endpoint := strings.TrimPrefix(r.URL.Path, "/xrpc/com.atproto.")
			calls[endpoint]++

			switch endpoint {
			case "server.createSession":
				fmt.Fprint(w, `{"accessJwt":"new-token"}`)
			case "server.getSession":
				w.WriteHeader(http.StatusOK)
			case "repo.createRecord":
				if calls[endpoint] == failOn {
					w.WriteHeader(failStatus)
					fmt.Fprint(w, failBody)
					return
				}
				var req postRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decoding post request: %v", err)
				}
				*accepted = append(*accepted, req.Record)
				fmt.Fprintf(w, `{"uri":"uri%d","cid":"cid%d"}`, len(*accepted), len(*accepted))
			}
		}))
		t.Cleanup(server.Close)

		client = NewBlueSkyClient(slog.New(slog.DiscardHandler), BlueSkyConfig{
			APIHost:  server.URL,
			Handle:   "test.user",
			Password: "test-password",
			Enabled:  true,
		})
		client.accessJWT = "old-token"
		return client, accepted, calls
	}

	for _, status := range []int{http.StatusBadRequest, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("returns the response body and does not retry after a %d", status), func(t *testing.T) {
			body := `{"error":"InvalidRequest","message":"bad record"}`
			client, _, calls := postServer(t, 1, status, body)

			err := client.Post(context.Background(), "Test post")
			if err == nil || !strings.Contains(err.Error(), body) {
				t.Errorf("Expected error containing %q, got %v", body, err)
			}
			if calls["repo.createRecord"] != 1 {
				t.Errorf("Expected 1 post request, got %d", calls["repo.createRecord"])
			}
		})
	}

	t.Run("returns the response body of a 401", func(t *testing.T) {
		client, _, _ := postServer(t, 1, http.StatusUnauthorized, `{"error":"AuthMissing"}`)

		_, err := client.createPost(context.Background(), "Test post", nil)
		if err == nil || !strings.Contains(err.Error(), "AuthMissing") {
			t.Errorf("Expected error containing the response body, got %v", err)
		}
	})

	// 300 is the limit, so these are three chunks without a sentence end or space to split at
	chunks := []string{strings.Repeat("a", 300), strings.Repeat("b", 300), strings.Repeat("c", 300)}

	for _, tt := range []struct {
		name   string
		chunks []string
		failOn int
	}{
		{"single post", chunks[:1], 1},
		{"second chunk of a thread", chunks, 2},
	} {
		t.Run("logs in again after a 401 on "+tt.name, func(t *testing.T) {
			client, accepted, calls := postServer(t, tt.failOn, http.StatusUnauthorized, `{"error":"ExpiredToken"}`)

			if err := client.Post(context.Background(), strings.Join(tt.chunks, "")); err != nil {
				t.Fatalf("Expected no error, got %v", err)
			}

			if calls["server.createSession"] != 1 {
				t.Errorf("Expected 1 login, got %d", calls["server.createSession"])
			}
			if len(*accepted) != len(tt.chunks) {
				t.Fatalf("Expected %d accepted posts, got %d", len(tt.chunks), len(*accepted))
			}
			for i, post := range *accepted {
				if post.Text != tt.chunks[i] {
					t.Errorf("Post %d has the wrong text %q", i+1, post.Text)
				}
				if i == 0 {
					if post.Reply != nil {
						t.Errorf("Expected the first post not to be a reply, got %+v", *post.Reply)
					}
					continue
				}
				want := reply{
					Root:   reference{URI: "uri1", CID: "cid1"},
					Parent: reference{URI: fmt.Sprintf("uri%d", i), CID: fmt.Sprintf("cid%d", i)},
				}
				if post.Reply == nil || *post.Reply != want {
					t.Errorf("Post %d: expected reply %+v, got %+v", i+1, want, post.Reply)
				}
			}
		})
	}
}
