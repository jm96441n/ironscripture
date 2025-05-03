package socials

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Maximum character count for a Bluesky post
const MaxBlueskyPostLength = 300

// BlueSkyConfig contains configuration for the Bluesky client
type BlueSkyConfig struct {
	APIHost  string
	Handle   string
	Password string
	Enabled  bool
}

// DefaultAPIHost is the default Bluesky API endpoint
const DefaultAPIHost = "https://bsky.social"

// BlueSkyClient handles posting to BlueSky social network
type BlueSkyClient struct {
	apiHost    string
	handle     string
	password   string
	accessJWT  string
	logger     *slog.Logger
	httpClient *http.Client
	enabled    bool
}

// NewBlueSkyClient creates a new BlueSky client
func NewBlueSkyClient(logger *slog.Logger, config BlueSkyConfig) *BlueSkyClient {
	client := &BlueSkyClient{
		apiHost:    config.APIHost,
		handle:     config.Handle,
		password:   config.Password,
		enabled:    config.Enabled,
		logger:     logger,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}

	if client.enabled {
		logger.InfoContext(context.Background(), "Bluesky client initialized",
			slog.String("handle", client.handle),
			slog.String("api_host", client.apiHost),
			slog.Bool("enabled", client.enabled))
	} else {
		logger.InfoContext(context.Background(), "Bluesky client disabled")
	}

	return client
}

// authRequest represents the authentication request structure
type authRequest struct {
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

// authResponse represents the authentication response structure
type authResponse struct {
	AccessJWT  string `json:"accessJwt"`
	RefreshJWT string `json:"refreshJwt"`
	DID        string `json:"did"`
	Handle     string `json:"handle"`
}

// Login authenticates with BlueSky and gets access tokens
func (c *BlueSkyClient) Login(ctx context.Context) error {
	reqBody := authRequest{
		Identifier: c.handle,
		Password:   c.password,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("error marshaling auth request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("%s/xrpc/com.atproto.server.createSession", c.apiHost),
		bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("error creating auth request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("error performing auth request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("auth request failed with status code: %d", resp.StatusCode)
	}

	var authResp authResponse
	if err := json.NewDecoder(resp.Body).Decode(&authResp); err != nil {
		return fmt.Errorf("error decoding auth response: %w", err)
	}

	c.accessJWT = authResp.AccessJWT

	c.logger.InfoContext(ctx, "Successfully logged in to Bluesky",
		slog.String("handle", c.handle))

	return nil
}

// ValidateSession checks if the current session is valid
func (c *BlueSkyClient) ValidateSession(ctx context.Context) bool {
	if c.accessJWT == "" {
		return false
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("%s/xrpc/com.atproto.server.getSession", c.apiHost), nil)
	if err != nil {
		c.logger.ErrorContext(ctx, "Error creating session validation request", slog.Any("err", err))
		return false
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", c.accessJWT))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logger.ErrorContext(ctx, "Error performing session validation request", slog.Any("err", err))
		return false
	}
	defer resp.Body.Close()

	// If we get a 200 OK, the session is valid
	if resp.StatusCode == http.StatusOK {
		c.logger.InfoContext(ctx, "Bluesky session is valid")
		return true
	}

	c.logger.InfoContext(ctx, "Bluesky session is invalid or expired",
		slog.Int("status_code", resp.StatusCode))
	return false
}

// postRequest represents the post creation request structure
type postRequest struct {
	Collection string     `json:"collection"`
	Repo       string     `json:"repo"`
	Record     postRecord `json:"record"`
}

// facet represents a rich text format feature in the post text
type facet struct {
	Index    facetIndex     `json:"index"`
	Features []facetFeature `json:"features"`
}

// facetIndex indicates the start and end position of a facet in the text
type facetIndex struct {
	ByteStart int `json:"byteStart"`
	ByteEnd   int `json:"byteEnd"`
}

// facetFeature represents a specific feature within a facet
type facetFeature struct {
	Type string `json:"$type,omitempty"`
	URI  string `json:"uri,omitempty"`
}

// postRecord represents the record structure within a post request
type postRecord struct {
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
	Reply     *reply    `json:"reply,omitempty"`
	Facets    []facet   `json:"facets,omitempty"`
}

// reply represents the reply structure for threaded posts
type reply struct {
	Root   reference `json:"root"`
	Parent reference `json:"parent"`
}

// reference represents a reference to another post
type reference struct {
	CID string `json:"cid"`
	URI string `json:"uri"`
}

// postResponse represents the response from creating a post
type postResponse struct {
	URI string `json:"uri"`
	CID string `json:"cid"`
}

// findLinkIndices finds links in text and returns their indices
func findLinkIndices(text string) map[string][]int {
	// Regular expression to find URLs in text
	urlRegex := regexp.MustCompile(`https?://[\w\-_]+(\.[\w\-_]+)+([\w\-\.,@?^=%&:/~\+#]*[\w\-\@?^=%&/~\+#])?`)

	matches := urlRegex.FindAllStringIndex(text, -1)
	links := make(map[string][]int)

	for _, match := range matches {
		start, end := match[0], match[1]
		url := text[start:end]
		links[url] = []int{start, end}
	}

	return links
}

// createLinkFacets creates facets for links in the text
func createLinkFacets(text string) []facet {
	links := findLinkIndices(text)
	facets := make([]facet, 0, len(links))

	for url, indices := range links {
		facets = append(facets, facet{
			Index: facetIndex{
				ByteStart: indices[0],
				ByteEnd:   indices[1],
			},
			Features: []facetFeature{
				{
					Type: "app.bsky.richtext.facet#link",
					URI:  url,
				},
			},
		})
	}

	return facets
}

// SplitTextForThread splits text into chunks suitable for a thread
// It tries to split at sentence boundaries when possible
func SplitTextForThread(text string) []string {
	if len(text) <= MaxBlueskyPostLength {
		return []string{text}
	}

	var chunks []string

	// Regular expression to match sentence boundaries (periods, question marks, exclamation points)
	sentenceEndRegex := regexp.MustCompile(`[.!?]\s+`)

	for len(text) > 0 {
		if len(text) <= MaxBlueskyPostLength {
			chunks = append(chunks, text)
			break
		}

		// Try to find a sentence boundary within the allowable length
		endPos := MaxBlueskyPostLength
		sentenceMatches := sentenceEndRegex.FindAllStringIndex(text[:endPos], -1)

		if len(sentenceMatches) > 0 {
			// Get the last sentence boundary position
			lastMatch := sentenceMatches[len(sentenceMatches)-1]
			endPos = lastMatch[1]
		} else {
			// If no sentence boundary, try to break at a space
			lastSpace := strings.LastIndex(text[:endPos], " ")
			if lastSpace > 0 {
				endPos = lastSpace + 1 // Include the space
			}
			// If no space found, just cut at the limit
		}

		chunks = append(chunks, text[:endPos])
		text = text[endPos:]

		// Trim leading whitespace from remaining text
		text = strings.TrimLeft(text, " \t\n")
	}

	return chunks
}

// CreatePost creates a single post on BlueSky
func (c *BlueSkyClient) CreatePost(ctx context.Context, text string) (*postResponse, error) {
	// If we have a token but it's not valid, clear it to force a new login
	if c.accessJWT != "" && !c.ValidateSession(ctx) {
		c.logger.InfoContext(ctx, "Bluesky session is invalid before post, logging in again")
		c.accessJWT = ""
	}

	// Login if we don't have a token
	if c.accessJWT == "" {
		if err := c.Login(ctx); err != nil {
			return nil, fmt.Errorf("failed to log in before posting: %w", err)
		}
	}

	// Create facets for any links in the text
	facets := createLinkFacets(text)

	reqBody := postRequest{
		Collection: "app.bsky.feed.post",
		Repo:       c.handle,
		Record: postRecord{
			Text:      text,
			CreatedAt: time.Now().UTC(),
			Facets:    facets,
		},
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("error marshaling post request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("%s/xrpc/com.atproto.repo.createRecord", c.apiHost),
		bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("error creating post request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", c.accessJWT))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error performing post request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		c.logger.InfoContext(ctx, "Unauthorized when posting, session might be expired - will retry with new login")
		c.accessJWT = "" // Clear token to force login on next attempt
		return nil, fmt.Errorf("unauthorized when posting, session may be expired")
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("post request failed with status code: %d", resp.StatusCode)
	}

	var postResp postResponse
	if err := json.NewDecoder(resp.Body).Decode(&postResp); err != nil {
		return nil, fmt.Errorf("error decoding post response: %w", err)
	}

	return &postResp, nil
}

// CreateReplyPost creates a reply to an existing post
func (c *BlueSkyClient) CreateReplyPost(ctx context.Context, text string, rootURI, rootCID, parentURI, parentCID string) (*postResponse, error) {
	// If we have a token but it's not valid, clear it to force a new login
	if c.accessJWT != "" && !c.ValidateSession(ctx) {
		c.logger.InfoContext(ctx, "Bluesky session is invalid before reply, logging in again")
		c.accessJWT = ""
	}

	// Login if we don't have a token
	if c.accessJWT == "" {
		if err := c.Login(ctx); err != nil {
			return nil, fmt.Errorf("failed to log in before posting: %w", err)
		}
	}

	// Create facets for any links in the text
	facets := createLinkFacets(text)

	reqBody := postRequest{
		Collection: "app.bsky.feed.post",
		Repo:       c.handle,
		Record: postRecord{
			Text:      text,
			CreatedAt: time.Now().UTC(),
			Facets:    facets,
			Reply: &reply{
				Root: reference{
					CID: rootCID,
					URI: rootURI,
				},
				Parent: reference{
					CID: parentCID,
					URI: parentURI,
				},
			},
		},
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("error marshaling reply request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("%s/xrpc/com.atproto.repo.createRecord", c.apiHost),
		bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("error creating reply request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", c.accessJWT))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error performing reply request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		c.logger.InfoContext(ctx, "Unauthorized when posting reply, session might be expired - will retry with new login")
		c.accessJWT = "" // Clear token to force login on next attempt
		return nil, fmt.Errorf("unauthorized when posting reply, session may be expired")
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reply request failed with status code: %d", resp.StatusCode)
	}

	var postResp postResponse
	if err := json.NewDecoder(resp.Body).Decode(&postResp); err != nil {
		return nil, fmt.Errorf("error decoding reply response: %w", err)
	}

	return &postResp, nil
}

// CreateThread posts a thread of messages, breaking up long text as needed
func (c *BlueSkyClient) CreateThread(ctx context.Context, text string) error {
	chunks := SplitTextForThread(text)
	if len(chunks) == 0 {
		return fmt.Errorf("no content to post")
	}

	// If only one chunk, post as a single message
	if len(chunks) == 1 {
		// Make up to 2 attempts in case of auth failure
		for attempt := 0; attempt < 2; attempt++ {
			_, err := c.CreatePost(ctx, chunks[0])
			if err != nil {
				// If unauthorized and it's the first attempt, try again
				if c.accessJWT == "" && attempt == 0 {
					c.logger.InfoContext(ctx, "Auth token cleared during post, will retry")
					continue
				}
				return err
			}
			return nil
		}
		return fmt.Errorf("failed to post after retry")
	}

	// Create the first post in the thread
	// Make up to 2 attempts in case of auth failure
	var rootPost *postResponse
	var err error

	for attempt := 0; attempt < 2; attempt++ {
		rootPost, err = c.CreatePost(ctx, chunks[0])
		if err != nil {
			// If unauthorized and it's the first attempt, try again
			if c.accessJWT == "" && attempt == 0 {
				c.logger.InfoContext(ctx, "Auth token cleared during post, will retry")
				continue
			}
			return fmt.Errorf("failed to post first message in thread: %w", err)
		}
		break
	}

	if rootPost == nil {
		return fmt.Errorf("failed to post first message in thread after retry")
	}

	rootURI := rootPost.URI
	rootCID := rootPost.CID
	parentURI := rootPost.URI
	parentCID := rootPost.CID

	// Create all subsequent posts as replies to the previous one
	for i := 1; i < len(chunks); i++ {
		var resp *postResponse

		// Make up to 2 attempts in case of auth failure
		for attempt := 0; attempt < 2; attempt++ {
			resp, err = c.CreateReplyPost(ctx, chunks[i], rootURI, rootCID, parentURI, parentCID)
			if err != nil {
				// If unauthorized and it's the first attempt, try again
				if c.accessJWT == "" && attempt == 0 {
					c.logger.InfoContext(ctx, "Auth token cleared during reply, will retry",
						slog.Int("chunk", i+1))
					continue
				}
				return fmt.Errorf("failed to post message %d in thread: %w", i+1, err)
			}
			break
		}

		if resp == nil {
			return fmt.Errorf("failed to post message %d in thread after retry", i+1)
		}

		// Update the parent reference for the next post in the thread
		parentURI = resp.URI
		parentCID = resp.CID

		// Add a small delay between posts to avoid rate limiting
		time.Sleep(500 * time.Millisecond)
	}

	return nil
}

// Post posts content to BlueSky, automatically handling threading for long posts
func (c *BlueSkyClient) Post(ctx context.Context, text string) error {
	if !c.enabled {
		c.logger.InfoContext(ctx, "Bluesky client is disabled, skipping post")
		return nil
	}

	if c.handle == "" || c.password == "" {
		return fmt.Errorf("bluesky credentials not configured")
	}

	// Check if we have a valid session before posting
	if c.accessJWT != "" && !c.ValidateSession(ctx) {
		c.logger.InfoContext(ctx, "Bluesky session is invalid, logging in again")
		c.accessJWT = "" // Clear the token to force login
	}

	chunks := SplitTextForThread(text)
	c.logger.InfoContext(ctx, "Posting to Bluesky",
		slog.Int("text_length", len(text)),
		slog.Int("chunks", len(chunks)))

	err := c.CreateThread(ctx, text)
	if err != nil {
		c.logger.ErrorContext(ctx, "Failed to post to Bluesky", slog.Any("error", err))
	} else {
		c.logger.InfoContext(ctx, "Successfully posted to Bluesky",
			slog.Int("chunks", len(chunks)))
	}

	return err
}
