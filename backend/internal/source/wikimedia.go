package source

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
)

const defaultWikimediaBaseURL = "https://commons.wikimedia.org/w/api.php"

type WikimediaAdapter struct {
	baseURL   *url.URL
	userAgent string
	client    *http.Client
}

func NewWikimediaAdapter(baseURL string, client *http.Client) (*WikimediaAdapter, error) {
	return NewWikimediaAdapterWithUserAgent(baseURL, "immersive-photo-gallery-ingestion/1.0", client)
}

// NewWikimediaAdapterWithUserAgent allows production workers to identify a
// contactable client as required by Wikimedia's API policy.
func NewWikimediaAdapterWithUserAgent(baseURL, userAgent string, client *http.Client) (*WikimediaAdapter, error) {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultWikimediaBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Host == "" {
		return nil, fmt.Errorf("source: invalid Wikimedia API URL")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if strings.TrimSpace(userAgent) == "" {
		return nil, fmt.Errorf("source: Wikimedia user agent is required")
	}
	return &WikimediaAdapter{baseURL: parsed, client: client, userAgent: strings.TrimSpace(userAgent)}, nil
}

func (a *WikimediaAdapter) List(ctx context.Context, query Query) (Page, error) {
	if strings.TrimSpace(query.Term) == "" {
		return Page{}, fmt.Errorf("source: Wikimedia search term is required")
	}
	limit := query.Limit
	if limit == 0 {
		limit = 10
	}
	if limit < 1 || limit > 50 {
		return Page{}, fmt.Errorf("source: Wikimedia limit must be between 1 and 50")
	}
	requestURL := *a.baseURL
	params := requestURL.Query()
	params.Set("action", "query")
	params.Set("format", "json")
	params.Set("generator", "search")
	params.Set("gsrsearch", query.Term)
	params.Set("gsrnamespace", "6")
	params.Set("gsrlimit", strconv.Itoa(limit))
	params.Set("prop", "imageinfo")
	params.Set("iiprop", "url|extmetadata")
	params.Set("iiextmetadatalanguage", "en")
	if query.Continue != "" {
		params.Set("gsroffset", query.Continue)
	}
	requestURL.RawQuery = params.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return Page{}, fmt.Errorf("source: create Wikimedia request: %w", err)
	}
	request.Header.Set("User-Agent", a.userAgent)
	response, err := a.client.Do(request)
	if err != nil {
		return Page{}, fmt.Errorf("source: Wikimedia request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return Page{}, &ingestion.HTTPError{StatusCode: response.StatusCode, Err: fmt.Errorf("Wikimedia response status %s", response.Status)}
	}
	var payload wikimediaResponse
	decoder := json.NewDecoder(response.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return Page{}, fmt.Errorf("source: decode Wikimedia response: %w", err)
	}
	if payload.Query == nil {
		return Page{}, fmt.Errorf("source: malformed Wikimedia response")
	}
	pageIDs := make([]string, 0, len(payload.Query.Pages))
	for id := range payload.Query.Pages {
		pageIDs = append(pageIDs, id)
	}
	sort.Strings(pageIDs)
	result := Page{Records: make([]ingestion.SourceRecord, 0, len(pageIDs))}
	if payload.Continue != nil {
		result.Continue = payload.Continue.SearchOffset.String()
	}
	for _, id := range pageIDs {
		item := payload.Query.Pages[id]
		if len(item.ImageInfo) == 0 {
			continue
		}
		info := item.ImageInfo[0]
		snapshot, err := json.Marshal(info.ExtMetadata)
		if err != nil {
			return Page{}, fmt.Errorf("source: encode license snapshot: %w", err)
		}
		licenseURL := cleanMetadata(metadataText(info.ExtMetadata["LicenseUrl"].Value))
		// Commons Public Domain files frequently omit a dedicated license URL.
		// The file page is still the authoritative attribution/licensing record.
		if licenseURL == "" {
			licenseURL = info.DescriptionURL
		}
		record := ingestion.SourceRecord{
			Provider: "wikimedia", ExternalID: strconv.FormatInt(item.PageID, 10), Title: wikimediaTitle(item.Title), Description: cleanMetadata(metadataText(info.ExtMetadata["ImageDescription"].Value)), SourceURL: info.DescriptionURL,
			MediaURL: info.URL, CreatorName: cleanMetadata(metadataText(info.ExtMetadata["Artist"].Value)),
			LicenseName: normalizeLicense(metadataText(info.ExtMetadata["LicenseShortName"].Value)), LicenseURL: licenseURL,
			AttributionText: cleanMetadata(metadataText(info.ExtMetadata["Credit"].Value)), LicenseSnapshot: string(snapshot), RetrievedAt: time.Now().UTC(),
		}
		result.Records = append(result.Records, record)
	}
	return result, nil
}

type wikimediaResponse struct {
	Continue *struct {
		SearchOffset json.Number `json:"gsroffset"`
	} `json:"continue"`
	Query *struct {
		Pages map[string]wikimediaPage `json:"pages"`
	} `json:"query"`
}

type wikimediaPage struct {
	PageID    int64                `json:"pageid"`
	Title     string               `json:"title"`
	ImageInfo []wikimediaImageInfo `json:"imageinfo"`
}

type wikimediaImageInfo struct {
	URL            string                           `json:"url"`
	DescriptionURL string                           `json:"descriptionurl"`
	ExtMetadata    map[string]wikimediaMetadataItem `json:"extmetadata"`
}

type wikimediaMetadataItem struct {
	Value json.RawMessage `json:"value"`
}

// metadataText accepts the real Commons metadata shape, whose extension
// fields can be strings, numbers, booleans, or null. RawMessage also preserves
// the original JSON scalar inside the stored license snapshot.
func metadataText(value json.RawMessage) string {
	if len(value) == 0 || string(value) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(value, &text); err == nil {
		return text
	}
	return strings.TrimSpace(string(value))
}

func cleanMetadata(value string) string {
	value = strings.NewReplacer(
		"<br>", "\n", "<br/>", "\n", "<br />", "\n",
		"</p>", "\n", "</div>", "\n", "</li>", "\n",
		"<BR>", "\n", "<BR/>", "\n", "<BR />", "\n",
		"</P>", "\n", "</DIV>", "\n", "</LI>", "\n",
	).Replace(value)
	var output strings.Builder
	inTag := false
	for _, runeValue := range html.UnescapeString(value) {
		switch runeValue {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				output.WriteRune(runeValue)
			}
		}
	}
	return strings.TrimSpace(output.String())
}

// wikimediaTitle turns the Commons page title into a displayable work title
// while retaining a safe fallback for unexpected source values.
func wikimediaTitle(value string) string {
	title := strings.TrimSpace(value)
	title = strings.TrimPrefix(title, "File:")
	if extension := strings.LastIndex(title, "."); extension > 0 {
		title = title[:extension]
	}
	return strings.TrimSpace(title)
}

func normalizeLicense(value string) string {
	license := strings.ToLower(cleanMetadata(value))
	switch {
	case strings.Contains(license, "public domain") || strings.HasPrefix(license, "pd"):
		return "Public Domain"
	case strings.Contains(license, "cc0"):
		return "CC0"
	case strings.Contains(license, "cc by-sa") || strings.Contains(license, "cc-by-sa"):
		return "CC BY-SA"
	case strings.Contains(license, "cc by") || strings.Contains(license, "cc-by"):
		return "CC BY"
	default:
		return cleanMetadata(value)
	}
}
