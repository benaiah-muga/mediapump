package studio

import "github.com/benaiah-muga/mediapump/internal/engine"

func resolveToolPath(configured, name string) string {
	return engine.ResolveTool(configured, name)
}
