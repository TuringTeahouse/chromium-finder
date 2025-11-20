package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const (
	gcsAPIBase     = "https://www.googleapis.com/storage/v1/b/chromium-browser-snapshots/o"
	gcsStorageBase = "https://commondatastorage.googleapis.com/chromium-browser-snapshots"
	gitilesBase    = "https://chromium.googlesource.com/chromium/src"
)

// GCSResponse represents the Google Cloud Storage API response
type GCSResponse struct {
	Kind          string   `json:"kind"`
	NextPageToken string   `json:"nextPageToken"`
	Prefixes      []string `json:"prefixes"`
	Items         []GCSObject `json:"items"`
}

// GCSObject represents a file in GCS
type GCSObject struct {
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Size        string            `json:"size"`
	Updated     string            `json:"updated"`
	MediaLink   string            `json:"mediaLink"`
	Metadata    map[string]string `json:"metadata"`
}

// Revisions represents the REVISIONS file content
type Revisions struct {
	Chromium         string `json:"chromium"`
	ChromiumBasePos  string `json:"chromium_base_position"`
	V8               string `json:"v8_revision"`
	WebRTC           string `json:"webrtc_revision"`
	Angle            string `json:"angle_revision"`
	Skia             string `json:"skia_revision"`
}

// Snapshot represents a Chromium binary snapshot
type Snapshot struct {
	Position     string
	GitHash      string
	Platform     string
	Version      string
	APIURL       string
	BaseURL      string
	Binaries     []BinaryFile
	TimeCreated  string
}

// BinaryFile represents a downloadable binary file
type BinaryFile struct {
	Name string
	URL  string
	Size int64
}

// GitilesCommit represents commit info from Gitiles
type GitilesCommit struct {
	Commit  string `json:"commit"`
	Tree    string `json:"tree"`
	Parents []string `json:"parents"`
	Author  GitilesAuthor `json:"author"`
	Committer GitilesAuthor `json:"committer"`
	Message string `json:"message"`
}

type GitilesAuthor struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Time  string `json:"time"`
}

func main() {
	platform := flag.String("platform", "", "Platform (e.g., Linux_x64, Mac, Win_x64, Android)")
	version := flag.String("version", "", "Version filter (e.g., v125, 125.0.6422.0, position number like 1000000, or git hash prefix)")
	limit := flag.Int("limit", 10, "Maximum number of results to return")
	listPlatforms := flag.Bool("list-platforms", false, "List all available platforms")
	flag.Parse()

	if *listPlatforms {
		if err := showPlatforms(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if *platform == "" {
		fmt.Println("Error: platform is required")
		fmt.Println("\nUse -list-platforms to see available platforms")
		flag.Usage()
		os.Exit(1)
	}

	fmt.Printf("Searching for Chromium binaries...\n")
	fmt.Printf("Platform: %s\n", *platform)

	// Try to resolve version to position if it looks like a version number
	versionFilter := *version
	if *version != "" {
		if resolvedPos, err := resolveVersionToPosition(*version); err == nil {
			fmt.Printf("Version: %s (resolved to position %s)\n", *version, resolvedPos)
			// Use a prefix of the position to find nearby snapshots
			// (exact position may not exist as a snapshot)
			if len(resolvedPos) >= 4 {
				versionFilter = resolvedPos[:len(resolvedPos)-2] // Use prefix for fuzzy matching
			} else {
				versionFilter = resolvedPos
			}
		} else {
			fmt.Printf("Version filter: %s\n", *version)
		}
	}
	fmt.Printf("Limit: %d\n\n", *limit)

	snapshots, err := findSnapshots(*platform, versionFilter, *limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if len(snapshots) == 0 {
		fmt.Println("No snapshots found matching criteria")
		return
	}

	fmt.Printf("Found %d snapshot(s):\n\n", len(snapshots))
	for i, snap := range snapshots {
		fmt.Printf("=== Snapshot %d ===\n", i+1)
		fmt.Printf("Position:     %s\n", snap.Position)
		if snap.GitHash != "" {
			fmt.Printf("Git Hash:     %s\n", snap.GitHash)
		}
		fmt.Printf("Platform:     %s\n", snap.Platform)
		if snap.Version != "" {
			fmt.Printf("Version:      %s\n", snap.Version)
		}
		fmt.Printf("Created:      %s\n", snap.TimeCreated)

		if len(snap.Binaries) > 0 {
			fmt.Printf("\nBinaries:\n")
			for _, bin := range snap.Binaries {
				sizeStr := formatSize(bin.Size)
				fmt.Printf("  - %s (%s)\n", bin.Name, sizeStr)
				fmt.Printf("    %s\n", bin.URL)
			}
		}

		fmt.Printf("\nBase URL:     %s\n", snap.BaseURL)
		fmt.Printf("API URL:      %s\n", snap.APIURL)
		fmt.Println()
	}
}

func formatSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func showPlatforms() error {
	url := fmt.Sprintf("%s?delimiter=/&prefix=", gcsAPIBase)
	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("failed to fetch platforms: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GCS API returned status %d", resp.StatusCode)
	}

	var gcsResp GCSResponse
	if err := json.NewDecoder(resp.Body).Decode(&gcsResp); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}

	fmt.Println("Available platforms:")
	fmt.Println()
	for _, prefix := range gcsResp.Prefixes {
		platform := strings.TrimSuffix(prefix, "/")
		fmt.Printf("  - %s\n", platform)
	}
	fmt.Println()
	fmt.Printf("Total: %d platforms\n", len(gcsResp.Prefixes))
	return nil
}

func findSnapshots(platform, versionFilter string, limit int) ([]Snapshot, error) {
	var snapshots []Snapshot
	var pageToken string
	maxPages := 10 // Prevent infinite loops

	for page := 0; page < maxPages && len(snapshots) < limit; page++ {
		// Build the prefix - if we have a filter, use it to narrow the search
		prefix := platform + "/"
		if versionFilter != "" && (isNumeric(versionFilter) || isHexString(versionFilter)) {
			// Add the filter as a prefix to narrow down the search
			prefix = platform + "/" + versionFilter
		}

		url := fmt.Sprintf("%s?delimiter=/&prefix=%s", gcsAPIBase, prefix)
		if pageToken != "" {
			url += "&pageToken=" + pageToken
		}
		url += "&maxResults=1000"

		resp, err := http.Get(url)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch snapshots: %w", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GCS API returned status %d", resp.StatusCode)
		}

		var gcsResp GCSResponse
		if err := json.NewDecoder(resp.Body).Decode(&gcsResp); err != nil {
			return nil, fmt.Errorf("failed to decode response: %w", err)
		}

		// Process each prefix (position/hash directory)
		for _, prefix := range gcsResp.Prefixes {
			if len(snapshots) >= limit {
				break
			}

			// Extract position from prefix (e.g., "Linux_x64/1000000/" -> "1000000")
			parts := strings.Split(strings.TrimSuffix(prefix, "/"), "/")
			if len(parts) < 2 {
				continue
			}
			position := parts[len(parts)-1]

			// Apply version filter if specified (already filtered at API level, but double-check)
			// Since we use prefix filtering in the API, most results should already match
			// This is just a safety check for edge cases
			if versionFilter != "" && !strings.HasPrefix(position, versionFilter) && position != versionFilter {
				continue
			}

			// Fetch REVISIONS file for this snapshot
			snapshot, err := fetchSnapshotDetails(platform, position)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to fetch details for %s: %v\n", position, err)
				continue
			}

			snapshots = append(snapshots, snapshot)
		}

		// Check if there are more pages
		pageToken = gcsResp.NextPageToken
		if pageToken == "" {
			break
		}
	}

	return snapshots, nil
}

func fetchSnapshotDetails(platform, position string) (Snapshot, error) {
	snapshot := Snapshot{
		Position: position,
		Platform: platform,
		BaseURL: fmt.Sprintf("%s/%s/%s/", gcsStorageBase, platform, position),
		APIURL: fmt.Sprintf("%s?prefix=%s/%s/", gcsAPIBase, platform, position),
	}

	// Fetch the REVISIONS file
	revisionsURL := fmt.Sprintf("%s/%s/%s/REVISIONS", gcsStorageBase, platform, position)
	resp, err := http.Get(revisionsURL)
	if err != nil {
		return snapshot, fmt.Errorf("failed to fetch REVISIONS: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return snapshot, fmt.Errorf("REVISIONS file not found (status %d)", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return snapshot, fmt.Errorf("failed to read REVISIONS: %w", err)
	}

	// Parse REVISIONS JSON
	var revisions map[string]interface{}
	if err := json.Unmarshal(body, &revisions); err != nil {
		return snapshot, fmt.Errorf("failed to parse REVISIONS: %w", err)
	}

	// Extract git hash from various fields
	// Try "got_revision" first (most common)
	if gotRevision, ok := revisions["got_revision"].(string); ok && len(gotRevision) == 40 {
		snapshot.GitHash = gotRevision
	} else if chromiumHash, ok := revisions["chromium"].(string); ok && len(chromiumHash) == 40 {
		// Fallback to "chromium" field
		snapshot.GitHash = chromiumHash
	} else if chromiumRev, ok := revisions["chromium_base_position"].(string); ok {
		// Fallback to extracting from position string
		if hash := extractHashFromPosition(chromiumRev); hash != "" {
			snapshot.GitHash = hash
		}
	}

	// Get list of binary files in this snapshot
	filesURL := fmt.Sprintf("%s?prefix=%s/%s/", gcsAPIBase, platform, position)
	filesResp, err := http.Get(filesURL)
	if err == nil && filesResp.StatusCode == http.StatusOK {
		defer filesResp.Body.Close()
		var gcsResp GCSResponse
		if json.NewDecoder(filesResp.Body).Decode(&gcsResp) == nil {
			for _, item := range gcsResp.Items {
				// Extract filename from path (e.g., "Linux_x64/1275306/chrome-linux.zip" -> "chrome-linux.zip")
				parts := strings.Split(item.Name, "/")
				if len(parts) > 0 {
					filename := parts[len(parts)-1]

					// Skip REVISIONS file in the binaries list
					if filename == "REVISIONS" {
						continue
					}

					// Parse size
					size := int64(0)
					if item.Size != "" {
						if s, err := strconv.ParseInt(item.Size, 10, 64); err == nil {
							size = s
						}
					}

					snapshot.Binaries = append(snapshot.Binaries, BinaryFile{
						Name: filename,
						URL:  fmt.Sprintf("%s/%s", gcsStorageBase, item.Name),
						Size: size,
					})

					// Use first file's timestamp as snapshot created time
					if snapshot.TimeCreated == "" {
						snapshot.TimeCreated = item.Updated
					}
				}
			}
		}
	}

	// Try to fetch version info from git commit
	if snapshot.GitHash != "" && len(snapshot.GitHash) == 40 { // Valid git hash
		version, _ := fetchVersionFromGit(snapshot.GitHash)
		snapshot.Version = version
	}

	return snapshot, nil
}

func fetchVersionFromGit(gitHash string) (string, error) {
	// Try to get commit info from Gitiles
	url := fmt.Sprintf("%s/+/%s?format=JSON", gitilesBase, gitHash)
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gitiles returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	// Gitiles prepends )]}'  to JSON responses for security
	bodyStr := string(body)
	if strings.HasPrefix(bodyStr, ")]}'") {
		bodyStr = strings.TrimPrefix(bodyStr, ")]}'")
		bodyStr = strings.TrimSpace(bodyStr)
	}

	var commit GitilesCommit
	if err := json.Unmarshal([]byte(bodyStr), &commit); err != nil {
		return "", err
	}

	// Extract version from commit message
	version := extractVersionFromMessage(commit.Message)
	return version, nil
}

func extractVersionFromMessage(message string) string {
	// Look for version patterns like "103.0.5060.134" or "Version 103.0.5060.134"
	versionRegex := regexp.MustCompile(`(?i)version\s+(\d+\.\d+\.\d+\.\d+)|(\d+\.\d+\.\d+\.\d+)`)
	matches := versionRegex.FindStringSubmatch(message)
	if len(matches) > 1 {
		for i := 1; i < len(matches); i++ {
			if matches[i] != "" {
				return matches[i]
			}
		}
	}
	return ""
}

func extractHashFromPosition(position string) string {
	// Extract commit number from "refs/heads/main@{#1000000}"
	re := regexp.MustCompile(`@\{#(\d+)\}`)
	matches := re.FindStringSubmatch(position)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

// resolveVersionToPosition converts a version string (e.g., "v125", "125", "125.0.6422.0")
// to a Chromium position number by querying the git repository
func resolveVersionToPosition(version string) (string, error) {
	// Check if it looks like a version number
	if !isVersionString(version) {
		return "", fmt.Errorf("not a version string")
	}

	// Normalize version (remove 'v' prefix)
	normalizedVersion := strings.TrimPrefix(version, "v")

	// Find matching tags
	tags, err := findVersionTags(normalizedVersion)
	if err != nil {
		return "", err
	}

	if len(tags) == 0 {
		return "", fmt.Errorf("no tags found for version %s", version)
	}

	// Use the first matching tag (usually the base version like 125.0.6422.0)
	tagName := tags[0]

	// Get commit info for this tag
	commitHash, position, err := getTagCommitInfo(tagName)
	if err != nil {
		return "", err
	}

	fmt.Printf("Resolved tag %s to commit %s at position %s\n", tagName, commitHash[:12], position)
	return position, nil
}

// isVersionString checks if the input looks like a version number
func isVersionString(s string) bool {
	// Match patterns like: v125, 125, 125.0, 125.0.6422, 125.0.6422.0
	versionRegex := regexp.MustCompile(`^v?\d+(\.\d+)*$`)
	return versionRegex.MatchString(s)
}

// findVersionTags queries Gitiles for tags matching the version pattern
func findVersionTags(version string) ([]string, error) {
	// First, try to fetch a specific tag if it looks complete
	if strings.Count(version, ".") >= 3 {
		// Full version like "125.0.6422.0"
		return []string{version}, nil
	}

	// For partial versions (like "125" or "125.0"), we need to search
	// We'll fetch tag refs and filter
	url := fmt.Sprintf("%s/+refs/tags?format=TEXT", gitilesBase)
	resp, err := http.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch tags: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gitiles returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	// Parse the response to find matching tags
	lines := strings.Split(string(body), "\n")
	var matchingTags []string
	versionPrefix := version + "."

	for _, line := range lines {
		// Lines are in format: "hash refs/tags/VERSION" (space-separated, not tab)
		parts := strings.Fields(line)
		if len(parts) != 2 {
			continue
		}

		tagRef := parts[1]
		if !strings.HasPrefix(tagRef, "refs/tags/") {
			continue
		}

		tagName := strings.TrimPrefix(tagRef, "refs/tags/")

		// Match exact version or version prefix
		if tagName == version || strings.HasPrefix(tagName, versionPrefix) {
			matchingTags = append(matchingTags, tagName)
		}
	}

	if len(matchingTags) > 0 {
		// Sort and return the first one (usually the .0.0 version)
		return matchingTags, nil
	}

	return nil, fmt.Errorf("no matching tags found")
}

// getTagCommitInfo retrieves commit hash and position for a given tag
func getTagCommitInfo(tagName string) (string, string, error) {
	url := fmt.Sprintf("%s/+/refs/tags/%s?format=JSON", gitilesBase, tagName)
	resp, err := http.Get(url)
	if err != nil {
		return "", "", fmt.Errorf("failed to fetch tag info: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("tag not found (status %d)", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}

	// Remove Gitiles JSON prefix
	bodyStr := string(body)
	if strings.HasPrefix(bodyStr, ")]}'") {
		bodyStr = strings.TrimPrefix(bodyStr, ")]}'")
		bodyStr = strings.TrimSpace(bodyStr)
	}

	var commit GitilesCommit
	if err := json.Unmarshal([]byte(bodyStr), &commit); err != nil {
		return "", "", fmt.Errorf("failed to parse commit: %w", err)
	}

	// Extract position from commit message
	// Look for "Cr-Branched-From: HASH-refs/heads/main@{#POSITION}"
	position := extractPositionFromCommitMessage(commit.Message)
	if position == "" {
		// If no branched-from, try to get the commit position directly
		position = extractCommitPosition(commit.Message)
	}

	if position == "" {
		return "", "", fmt.Errorf("could not extract position from commit message")
	}

	return commit.Commit, position, nil
}

// extractPositionFromCommitMessage extracts the position from Cr-Branched-From or Cr-Commit-Position
func extractPositionFromCommitMessage(message string) string {
	// Try to find Cr-Branched-From first (for release branches)
	branchedFromRegex := regexp.MustCompile(`Cr-Branched-From:.*@\{#(\d+)\}`)
	matches := branchedFromRegex.FindStringSubmatch(message)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

// extractCommitPosition extracts position from Cr-Commit-Position
func extractCommitPosition(message string) string {
	commitPosRegex := regexp.MustCompile(`Cr-Commit-Position:.*@\{#(\d+)\}`)
	matches := commitPosRegex.FindStringSubmatch(message)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

func matchesFilter(position, filter string) bool {
	// Check if position matches the filter
	// Filter can be:
	// 1. Exact position number (e.g., "1000000")
	// 2. Position prefix (e.g., "1000" matches "1000000", "1000015", etc.)
	// 3. Git hash (40-char hex string)

	// Exact match
	if position == filter {
		return true
	}

	// Determine if position is a numeric ID or git hash
	isNumericPosition := isNumeric(position)
	isNumericFilter := isNumeric(filter)

	// For numeric positions and filters
	if isNumericPosition && isNumericFilter {
		return strings.HasPrefix(position, filter)
	}

	// For git hash filters (40-char hex)
	if len(filter) >= 7 && !isNumericFilter && isHexString(filter) {
		return strings.HasPrefix(position, filter)
	}

	// Don't match if types don't align
	return false
}

func isNumeric(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

func isHexString(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
