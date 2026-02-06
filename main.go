package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/manifoldco/promptui"
)

// ConfigFile is the location of the state file
var ConfigFile = filepath.Join(os.Getenv("HOME"), ".watch_state.json")

// VideoExtensions defines supported formats
var VideoExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".webm": true,
}

// State represents the persisted user configuration
type State struct {
	BaseDir      string `json:"base_dir"`
	SeriesName   string `json:"series_name"`
	EpisodeIndex int    `json:"episode_index"`
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "configure" {
		configure()
	} else {
		playNext()
	}
}

func playNext() {
	state, err := loadState()
	if err != nil || state.BaseDir == "" || state.SeriesName == "" {
		configure()
		return
	}

	seriesPath := filepath.Join(state.BaseDir, state.SeriesName)
	episodes, err := getVideoFiles(seriesPath)
	if err != nil {
		fmt.Printf("Error reading directory: %v\n", err)
		os.Exit(1)
	}

	// 1. Handle empty directory (files might have been moved/deleted)
	if len(episodes) == 0 {
		fmt.Println("No video files found in the current series directory.")
		// Optional: Try to skip to next season immediately? 
		// For now, let's treat it as a finish event to trigger the season search.
	}

	// 2. Check if the index is within bounds (Series Finished logic)
	if state.EpisodeIndex >= len(episodes) {
		fmt.Printf("Finished %s. Checking for next season...\n", state.SeriesName)
		
		nextSeries, found := findNextSeason(state.BaseDir, state.SeriesName)
		if found {
			fmt.Printf("Found next season: %s\n", nextSeries)
			
			state.SeriesName = nextSeries
			state.EpisodeIndex = 0
			
			if err := saveState(state); err != nil {
				fmt.Printf("Error saving state: %v\n", err)
				os.Exit(1)
			}
			
			playNext()
			return
		}

		fmt.Println("No more episodes found and no subsequent season detected.")
		os.Exit(0)
	}

	fileToPlay := episodes[state.EpisodeIndex]
	fullPath := filepath.Join(seriesPath, fileToPlay)

	fmt.Printf("Playing: %s\n", fileToPlay)
	
	cmd := exec.Command("mpv", fullPath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		fmt.Printf("Error playing file: %v\n", err)
		os.Exit(1)
	}

	state.EpisodeIndex++
	if err := saveState(state); err != nil {
		fmt.Printf("Warning: Could not save progress: %v\n", err)
	} else {
		fmt.Println("Progress saved. Next episode queued.")
	}
}

func configure() {
	fmt.Println("Lazywatch CLI Configuration")
	
	currentState, _ := loadState()

	// 1. Configure Base Directory
	promptDir := promptui.Prompt{
		Label:    "Path to series directory (The parent folder containing all your series)",
		Default:  currentState.BaseDir,
		Validate: validateDir,
	}

	baseDir, err := promptDir.Run()
	if err != nil {
		fmt.Printf("Prompt failed %v\n", err)
		return
	}

	// 2. Pick Series (Folder Selection - Filtered)
	seriesList, err := getDirectoriesWithVideos(baseDir)
	if err != nil {
		fmt.Printf("Error reading directory: %v\n", err)
		return
	}

	if len(seriesList) == 0 {
		fmt.Println("No folders containing video files found in that directory.")
		return
	}

	promptSeries := promptui.Select{
		Label: "Select Series",
		Items: seriesList,
		Size:  10,
		Searcher: func(input string, index int) bool {
			return strings.Contains(strings.ToLower(seriesList[index]), strings.ToLower(input))
		},
	}

	_, seriesName, err := promptSeries.Run()
	if err != nil {
		fmt.Printf("Prompt failed %v\n", err)
		return
	}

	// 3. Pick Episode (File Selection)
	fullSeriesPath := filepath.Join(baseDir, seriesName)
	episodes, err := getVideoFiles(fullSeriesPath)
	if err != nil {
		fmt.Printf("Error reading episodes: %v\n", err)
		return
	}

	if len(episodes) == 0 {
		fmt.Println("No video files found in that series folder.")
		return
	}

	promptEp := promptui.Select{
		Label: "Select Starting Episode",
		Items: episodes,
		Size:  15,
		Searcher: func(input string, index int) bool {
			return strings.Contains(strings.ToLower(episodes[index]), strings.ToLower(input))
		},
	}

	index, _, err := promptEp.Run()
	if err != nil {
		fmt.Printf("Prompt failed %v\n", err)
		return
	}

	// Save Configuration
	newState := State{
		BaseDir:      baseDir,
		SeriesName:   seriesName,
		EpisodeIndex: index,
	}

	if err := saveState(newState); err != nil {
		fmt.Printf("Error saving config: %v\n", err)
		return
	}

	fmt.Printf("Configuration saved at %s. Run './watch' to start watching.\n", ConfigFile)
}

// --- Helpers ---

func loadState() (State, error) {
	var s State
	data, err := os.ReadFile(ConfigFile)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(data, &s)
	return s, err
}

func saveState(s State) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ConfigFile, data, 0644)
}

func validateDir(input string) error {
	info, err := os.Stat(input)
	if err != nil {
		return fmt.Errorf("directory does not exist")
	}
	if !info.IsDir() {
		return fmt.Errorf("path is not a directory")
	}
	return nil
}

// getDirectoriesWithVideos returns a sorted list of subdirectories that explicitly contain valid video files
func getDirectoriesWithVideos(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			// Check if this directory contains at least one video file
			fullPath := filepath.Join(path, e.Name())
			if containsVideoFiles(fullPath) {
				dirs = append(dirs, e.Name())
			}
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}

// containsVideoFiles checks if a directory has at least one supported video file
func containsVideoFiles(path string) bool {
	entries, err := os.ReadDir(path)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if VideoExtensions[ext] {
				return true
			}
		}
	}
	return false
}

// findNextSeason looks for the current series in the directory list and returns the next one if available
func findNextSeason(baseDir, currentSeries string) (string, bool) {
	// We reuse getDirectoriesWithVideos so we only auto-advance to folders that actually have content
	allSeries, err := getDirectoriesWithVideos(baseDir)
	if err != nil {
		return "", false
	}

	for i, name := range allSeries {
		if name == currentSeries {
			// Check if there is a next folder in the list
			if i+1 < len(allSeries) {
				return allSeries[i+1], true
			}
			break
		}
	}
	return "", false
}

// getVideoFiles returns a sorted list of video files in the given path
func getVideoFiles(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if VideoExtensions[ext] {
				files = append(files, e.Name())
			}
		}
	}
	sort.Strings(files)
	return files, nil
}