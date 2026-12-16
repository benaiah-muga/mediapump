package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/benaiah-muga/mediapump/internal/store"
)

// collectProjectFileIDs returns every library file referenced by an editor
// project. It walks clips, audio tracks, overlays, and subtitle entries first
// so a video project's primary source is the first video clip.
func collectProjectFileIDs(document json.RawMessage) []string {
	var root any
	if err := json.Unmarshal(document, &root); err != nil {
		return nil
	}
	ids := []string{}
	seen := map[string]bool{}
	add := func(value any) { collectJSONFileIDs(value, &ids, seen) }
	if object, ok := root.(map[string]any); ok {
		for _, key := range []string{"clips", "audioTracks", "overlays", "subtitles"} {
			if value, ok := object[key]; ok {
				add(value)
			}
		}
	}
	add(root)
	return ids
}

func collectJSONFileIDs(value any, ids *[]string, seen map[string]bool) {
	switch typed := value.(type) {
	case map[string]any:
		for _, key := range sortedKeys(typed) {
			child := typed[key]
			switch key {
			case "fileId", "subtitleFileId", "watermarkFileId", "audioReplacementFileId", "sourceFileId":
				if text, ok := child.(string); ok && strings.TrimSpace(text) != "" && !seen[text] {
					seen[text] = true
					*ids = append(*ids, text)
				}
			default:
				collectJSONFileIDs(child, ids, seen)
			}
		}
	case []any:
		for _, child := range typed {
			collectJSONFileIDs(child, ids, seen)
		}
	}
}

func sortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// collectProjectAssets resolves library file IDs and subtitle sidecars into
// absolute paths for the Rust project renderer.
func collectProjectAssets(st *store.Store, document json.RawMessage) (map[string]string, []string, error) {
	ids := collectProjectFileIDs(document)
	assets := map[string]string{}
	for _, id := range ids {
		file, err := st.GetLibraryFile(id)
		if err != nil {
			if store.IsNotFound(err) {
				return nil, nil, fmt.Errorf("project asset %q is no longer in the library", id)
			}
			return nil, nil, err
		}
		if file.Missing {
			return nil, nil, fmt.Errorf("project asset %q is missing from disk", id)
		}
		assets[id] = file.Path
	}
	var root map[string]any
	if err := json.Unmarshal(document, &root); err == nil {
		if subtitles, ok := root["subtitles"].([]any); ok {
			for _, raw := range subtitles {
				entry, _ := raw.(map[string]any)
				fileID, _ := entry["fileId"].(string)
				if strings.TrimSpace(fileID) == "" {
					continue
				}
				index := intFromAny(entry["subtitleIndex"])
				file, err := st.GetLibraryFile(fileID)
				if err != nil {
					return nil, nil, err
				}
				if index < 0 || index >= len(file.SubtitleFiles) {
					return nil, nil, fmt.Errorf("subtitle %d for %q is not available", index, file.Title)
				}
				subtitle := file.SubtitleFiles[index]
				if strings.TrimSpace(subtitle.Path) == "" {
					return nil, nil, fmt.Errorf("subtitle %d for %q has no file path", index, file.Title)
				}
				assets[fmt.Sprintf("%s:subtitle:%d", fileID, index)] = subtitle.Path
			}
		}
	}
	return assets, ids, nil
}

func intFromAny(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case string:
		number, _ := strconv.Atoi(typed)
		return number
	default:
		return 0
	}
}

// prepareOperationConfig resolves conversion/image config file references into
// engine-friendly paths while preserving the original library file IDs.
func prepareOperationConfig(config map[string]any, st *store.Store) (map[string]any, map[string]string, error) {
	ids := []string{}
	seen := map[string]bool{}
	collectJSONFileIDs(config, &ids, seen)
	assets := map[string]string{}
	for _, id := range ids {
		file, err := st.GetLibraryFile(id)
		if err != nil {
			if store.IsNotFound(err) {
				return nil, nil, fmt.Errorf("asset %q is no longer in the library", id)
			}
			return nil, nil, err
		}
		if file.Missing {
			return nil, nil, fmt.Errorf("asset %q is missing from disk", id)
		}
		assets[id] = file.Path
	}
	if subtitleID := strings.TrimSpace(stringValue(config["subtitleFileId"])); subtitleID != "" {
		file, err := st.GetLibraryFile(subtitleID)
		if err != nil {
			return nil, nil, err
		}
		index := intFromAny(config["subtitleIndex"])
		if index < 0 || index >= len(file.SubtitleFiles) {
			return nil, nil, errors.New("the selected subtitle is no longer available")
		}
		config["subtitlesPath"] = file.SubtitleFiles[index].Path
	}
	if replacementID := strings.TrimSpace(stringValue(config["audioReplacementFileId"])); replacementID != "" {
		file, err := st.GetLibraryFile(replacementID)
		if err != nil {
			return nil, nil, err
		}
		config["audioReplacementPath"] = file.Path
	}
	return config, assets, nil
}
