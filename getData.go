package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"random-discogs-item/models"

	"github.com/joho/godotenv"
)

// Reuse a single HTTP client and cache token/username to avoid repeated work
var (
	httpClient  = &http.Client{Timeout: 15 * time.Second}
	cachedToken string
	cachedUser  string
)

func addAuth(req *http.Request) {
	token := getToken()
	if token != "" {
		req.Header.Set("Authorization", "Discogs token="+token)
	}
}

func getToken() string {
	if cachedToken != "" {
		return cachedToken
	}
	// Loads .env from the current working directory, if present (e.g. local
	// dev via `go run .`/`make run`). In the container DISCOGS_TOKEN is set
	// directly, so there's no .env to load and this is a no-op.
	_ = godotenv.Load()
	cachedToken = os.Getenv("DISCOGS_TOKEN")
	return cachedToken
}

func getUsername() (string, error) {
	if cachedUser != "" {
		return cachedUser, nil
	}

	req, err := http.NewRequest("GET", "https://api.discogs.com/oauth/identity", nil)
	if err != nil {
		return "", err
	}
	addAuth(req)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("unexpected status from /oauth/identity: %s", resp.Status)
	}

	// Use Decoder directly to stream and avoid double-marshalling
	var data struct {
		Username string `json:"username"`
	}
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&data); err != nil {
		return "", fmt.Errorf("failed to decode oauth/identity response: %w", err)
	}
	if data.Username == "" {
		return "", fmt.Errorf("username not found in response")
	}
	cachedUser = data.Username
	return cachedUser, nil
}

func getFolders() ([]models.CollectionFolder, error) {
	username, err := getUsername()
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf("https://api.discogs.com/users/%s/collection/folders", username)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	addAuth(req)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status from folders endpoint: %s", resp.Status)
	}

	var data struct {
		Folders []models.CollectionFolder `json:"folders"`
	}
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&data); err != nil {
		return nil, fmt.Errorf("failed to decode folders response: %w", err)
	}
	return data.Folders, nil
}

func getFolderItems(folderID int, folderName string) ([]models.Record, error) {
	username, err := getUsername()
	if err != nil {
		return nil, err
	}
	records := []models.Record{}

	for page := 1; ; page++ {
		url := fmt.Sprintf("https://api.discogs.com/users/%s/collection/folders/%d/releases?page=%d", username, folderID, page)
		if debug {
			log.Println("Fetching URL:", url)
		}
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return nil, err
		}
		addAuth(req)

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			return nil, fmt.Errorf("unexpected status fetching folder items: %s", resp.Status)
		}

		var data struct {
			Releases   []models.Record `json:"releases"`
			Pagination struct {
				Pages int `json:"pages"`
			} `json:"pagination"`
		}
		dec := json.NewDecoder(resp.Body)
		decErr := dec.Decode(&data)
		resp.Body.Close()
		if decErr != nil {
			return nil, fmt.Errorf("failed to decode folder items response: %w", decErr)
		}

		for _, r := range data.Releases {
			r.FolderName = folderName
			records = append(records, r)
		}

		if data.Pagination.Pages <= page || data.Pagination.Pages == 0 {
			break
		}
	}
	return records, nil
}

func getLengthOfCollection() (int, error) {
	username, err := getUsername()
	if err != nil {
		return 0, err
	}
	url := fmt.Sprintf("https://api.discogs.com/users/%s/collection/folders/0", username)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, err
	}
	addAuth(req)

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("unexpected status from collection length endpoint: %s", resp.Status)
	}

	var data struct {
		Count int `json:"count"`
	}
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&data); err != nil {
		return 0, fmt.Errorf("failed to decode collection length response: %w", err)
	}
	if data.Count == 0 {
		return 0, fmt.Errorf("count not found in response")
	}
	return data.Count, nil
}

func getTracklist(releaseResourceURL string) ([]models.Track, error) {
	req, err := http.NewRequest("GET", releaseResourceURL, nil)
	if err != nil {
		return nil, err
	}
	addAuth(req)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status from release endpoint: %s", resp.Status)
	}

	var data struct {
		Tracklist []models.Track `json:"tracklist"`
	}
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&data); err != nil {
		return nil, fmt.Errorf("failed to decode release response: %w", err)
	}
	return data.Tracklist, nil
}

func getRecordsFromCache() ([]models.Record, error) {
	cacheFile := cacheDir() + "records_cache.json"
	file, err := os.Open(cacheFile)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var records []models.Record
	dec := json.NewDecoder(file)
	if err := dec.Decode(&records); err != nil {
		return nil, err
	}
	return records, nil
}
