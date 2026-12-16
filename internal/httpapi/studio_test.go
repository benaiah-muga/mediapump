package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func TestStudioProjectKindIsImmutable(t *testing.T) {
	api := newTestAPI(t, false)
	api.authenticate()
	response, data := api.doJSON(http.MethodPost, "/api/v1/studio/projects", map[string]any{
		"kind": "video", "name": "Locked kind", "document": map[string]any{"version": 1},
	}, nil)
	wantStatus(t, response, data, http.StatusCreated)
	project := decode[model.StudioProject](t, data)
	response, data = api.doJSON(http.MethodPut, "/api/v1/studio/projects/"+project.ID, map[string]any{
		"kind": "audio", "name": "Locked kind", "document": map[string]any{"version": 1},
	}, nil)
	wantError(t, response, data, http.StatusBadRequest, "validation_error")
}
