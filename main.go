package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"

	"random-discogs-item/models"
)

//go:embed static/index.html
var indexHTML []byte

var debug bool

type randomItemResponse struct {
	Title      string         `json:"title"`
	Artists    []string       `json:"artists"`
	Year       int            `json:"year"`
	CoverImage string         `json:"cover_image"`
	Thumb      string         `json:"thumb"`
	Folder     string         `json:"folder"`
	Genres     []string       `json:"genres"`
	Styles     []string       `json:"styles"`
	Labels     []string       `json:"labels"`
	Tracklist  []models.Track `json:"tracklist,omitempty"`
}

func main() {
	debug = os.Getenv("DEBUG") == "true"

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Distroless images have no shell/curl for a container healthcheck to
	// exec, so the binary itself can act as the healthcheck probe.
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		os.Exit(runHealthcheck(port))
	}

	startTrmnlScheduler()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/random", handleRandom)
	mux.HandleFunc("/healthz", handleHealthz)
	mux.HandleFunc("/", handleIndex)

	log.Printf("Listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

func runHealthcheck(port string) int {
	resp, err := http.Get("http://localhost:" + port + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		return 1
	}
	resp.Body.Close()
	return 0
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(indexHTML)
}

func handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

var errNoRecords = errors.New("no records available for the given filters")

// selectRandomRecord refreshes the cache if needed and picks a random record
// matching the given filters. Shared by the HTTP handler and the TRMNL
// scheduler.
func selectRandomRecord(who string, singles, notShared, forceUpdate bool) (models.Record, error) {
	collectionLength, err := getLengthOfCollection()
	if err != nil {
		return models.Record{}, fmt.Errorf("failed to get collection length: %w", err)
	}
	cacheLength := getCacheLength()

	if cacheLength != collectionLength || forceUpdate {
		log.Printf("Cached records is a different length (%d vs %d), updating cache...", cacheLength, collectionLength)
		if err := updateCache(); err != nil {
			return models.Record{}, fmt.Errorf("failed to update cache: %w", err)
		}
	} else if debug {
		log.Println("Cache is up to date, no need to update.")
	}

	allRecords, err := getRecordsFromCache()
	if err != nil {
		return models.Record{}, fmt.Errorf("failed to read cache: %w", err)
	}
	filteredRecords := filterRecords(allRecords, who, singles, notShared)

	if len(filteredRecords) == 0 {
		return models.Record{}, errNoRecords
	}
	return getRandomItem(filteredRecords), nil
}

func handleRandom(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	who := q.Get("who")
	if who == "" {
		who = "both"
	}
	validWho := map[string]bool{"alice": true, "james": true, "both": true}
	if !validWho[who] {
		http.Error(w, "invalid who: must be one of alice, james, both", http.StatusBadRequest)
		return
	}

	singles := q.Get("singles") == "true"
	notShared := q.Get("not-shared") == "true"
	forceUpdate := q.Get("force-update") == "true"

	item, err := selectRandomRecord(who, singles, notShared, forceUpdate)
	if err != nil {
		if errors.Is(err, errNoRecords) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		log.Println("failed to select random record:", err)
		http.Error(w, "failed to reach discogs api", http.StatusBadGateway)
		return
	}

	response := toResponse(item)
	tracklist, err := getTracklist(item.BasicInformation.ResourceURL)
	if err != nil {
		// Tracks are a nice-to-have; don't fail the whole request over them.
		log.Println("failed to fetch tracklist:", err)
	} else {
		response.Tracklist = tracklist
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Println("failed to encode response:", err)
	}
}

func toResponse(record models.Record) randomItemResponse {
	artists := make([]string, 0, len(record.BasicInformation.Artists))
	for _, artist := range record.BasicInformation.Artists {
		artists = append(artists, artist.Name)
	}
	labels := make([]string, 0, len(record.BasicInformation.Labels))
	for _, label := range record.BasicInformation.Labels {
		labels = append(labels, label.Name)
	}
	return randomItemResponse{
		Title:      record.BasicInformation.Title,
		Artists:    artists,
		Year:       record.BasicInformation.Year,
		CoverImage: record.BasicInformation.CoverImage,
		Thumb:      record.BasicInformation.Thumb,
		Folder:     record.FolderName,
		Genres:     record.BasicInformation.Genres,
		Styles:     record.BasicInformation.Styles,
		Labels:     labels,
	}
}

func filterRecords(all []models.Record, who string, singles bool, notShared bool) []models.Record {
	filtered := []models.Record{}
	addFolders := func(names ...string) {
		for _, name := range names {
			filtered = append(filtered, filterRecordsByFolder(all, name)...)
		}
	}

	switch who {
	case "alice":
		addFolders("Alice LPs")
		if singles {
			addFolders("Alice Singles")
		}
	case "james":
		addFolders("James LPs")
		if singles {
			addFolders("James Singles")
		}
	case "both":
		addFolders("James LPs", "Alice LPs")
		if singles {
			addFolders("James Singles", "Alice Singles")
		}
	}
	if !notShared {
		addFolders("Shared LPs")
		if singles {
			addFolders("Shared Singles")
		}
	}
	return filtered
}

func cacheDir() string {
	if dir := os.Getenv("CACHE_DIR"); dir != "" {
		return dir + "/"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	return home + "/.cache/random-discogs-item/"
}

func checkCacheDir() error {
	dir := cacheDir()
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return os.MkdirAll(dir, 0755)
	}
	return nil
}

func getCacheLength() int {
	cacheFile := cacheDir() + "records_cache.json"
	file, err := os.Open(cacheFile)
	if err != nil {
		// Treat a missing/unreadable cache as empty, forcing a refresh
		return 0
	}
	defer file.Close()

	var records []models.Record
	if err := json.NewDecoder(file).Decode(&records); err != nil {
		log.Println("failed to decode cache file, treating as empty:", err)
		return 0
	}
	return len(records)
}

func updateCache() error {
	records := []models.Record{}

	folders, err := getFolders()
	if err != nil {
		return err
	}
	for _, folder := range folders {
		if folder.Name == "All" {
			continue
		}
		if debug {
			log.Printf("Folder ID: %d, Name: %s, Count: %d, Resource URL: %s\n",
				folder.ID, folder.Name, folder.Count, folder.ResourceURL)
		}
		items, err := getFolderItems(folder.ID, folder.Name)
		if err != nil {
			return err
		}
		records = append(records, items...)
	}

	// Check and create cache directory
	if err := checkCacheDir(); err != nil {
		return err
	}

	// Save records to cache file
	cacheFile := cacheDir() + "records_cache.json"
	file, err := os.Create(cacheFile)
	if err != nil {
		return err
	}
	defer file.Close()

	if err := json.NewEncoder(file).Encode(records); err != nil {
		return err
	}
	log.Println("Records cached to", cacheFile)
	return nil
}

func filterRecordsByFolder(records []models.Record, folderName string) []models.Record {
	filtered := []models.Record{}
	for _, record := range records {
		if record.FolderName == folderName {
			filtered = append(filtered, record)
		}
	}
	return filtered
}

func getRandomItem(records []models.Record) models.Record {
	if len(records) == 0 {
		log.Fatal("No records available to select from.")
	}
	return records[rand.Intn(len(records))]
}

// startTrmnlScheduler starts a background loop that pushes a fresh random
// item to a TRMNL webhook plugin on a timer, if TRMNL_WEBHOOK_URL is set.
func startTrmnlScheduler() {
	webhookURL := os.Getenv("TRMNL_WEBHOOK_URL")
	if webhookURL == "" {
		return
	}

	interval := 15 * time.Minute
	if v := os.Getenv("TRMNL_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			log.Printf("invalid TRMNL_INTERVAL %q, using default %s: %v", v, interval, err)
		} else {
			interval = d
		}
	}

	log.Printf("Pushing a random item to TRMNL every %s", interval)
	go func() {
		for {
			if err := pushRandomItemToTrmnl(webhookURL); err != nil {
				log.Println("failed to push item to TRMNL:", err)
			}
			time.Sleep(interval)
		}
	}()
}

// trmnlPayloadSizeLimit stays under TRMNL's documented 2kb-per-request limit
// for free accounts (5kb for TRMNL+), leaving headroom for JSON overhead.
const trmnlPayloadSizeLimit = 1900

// pushRandomItemToTrmnl picks a random record and POSTs it to a TRMNL
// webhook plugin as merge_variables. See:
// https://docs.trmnl.com/go/private-plugins/webhooks
func pushRandomItemToTrmnl(webhookURL string) error {
	record, err := selectRandomRecord("both", false, false, false)
	if err != nil {
		return err
	}

	response := toResponse(record)
	response.Thumb = "" // unused on the device; keep the payload small

	tracklist, err := getTracklist(record.BasicInformation.ResourceURL)
	if err != nil {
		log.Println("failed to fetch tracklist for TRMNL push:", err)
	} else {
		response.Tracklist = tracklist
	}

	body, err := marshalTrmnlPayload(response)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to build TRMNL request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to reach TRMNL webhook: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status from TRMNL webhook: %s", resp.Status)
	}
	log.Printf("Pushed %q (%s) to TRMNL", response.Title, response.Folder)
	return nil
}

// marshalTrmnlPayload wraps response as TRMNL merge_variables. If it comes
// out over trmnlPayloadSizeLimit (most likely from a long tracklist), it
// drops the tracklist and re-marshals rather than failing the push outright.
func marshalTrmnlPayload(response randomItemResponse) ([]byte, error) {
	payload := struct {
		MergeVariables randomItemResponse `json:"merge_variables"`
	}{MergeVariables: response}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal TRMNL payload: %w", err)
	}

	if len(body) > trmnlPayloadSizeLimit && len(response.Tracklist) > 0 {
		log.Printf("TRMNL payload too large (%d bytes), dropping tracklist", len(body))
		payload.MergeVariables.Tracklist = nil
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal TRMNL payload: %w", err)
		}
	}
	return body, nil
}
