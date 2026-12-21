package daemon

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
)

// REST routes. Each is a thin adapter over a core operation; keep the
// operation names aligned with the MCP tool names.
func mountREST(mux *http.ServeMux, c *core) {
	mux.HandleFunc("POST "+APIPrefix+"/screens/markdown", func(w http.ResponseWriter, r *http.Request) {
		var in showMarkdownInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, &argError{"invalid JSON body: " + err.Error()})
			return
		}
		res, err := c.showMarkdown(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pushResponse{Status: res.Status, ImagePNG: res.PNG})
	})

	mux.HandleFunc("POST "+APIPrefix+"/screens/image", func(w http.ResponseWriter, r *http.Request) {
		var in showImageInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, &argError{"invalid JSON body: " + err.Error()})
			return
		}
		res, err := c.showImage(r.Context(), in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pushResponse{Status: res.Status, ImagePNG: res.PNG})
	})

	mux.HandleFunc("POST "+APIPrefix+"/screens/clear", func(w http.ResponseWriter, r *http.Request) {
		var in clearInput
		if !decodeOptional(w, r, &in) {
			return
		}
		st, err := c.clear(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("GET "+APIPrefix+"/history", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.listHistory())
	})

	mux.HandleFunc("POST "+APIPrefix+"/history/{id}/reshow", func(w http.ResponseWriter, r *http.Request) {
		var in reshowInput
		if !decodeOptional(w, r, &in) {
			return
		}
		in.ID = r.PathValue("id")
		res, err := c.reshow(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pushResponse{Status: res.Status, ImagePNG: res.PNG})
	})

	mux.HandleFunc("POST "+APIPrefix+"/baselines/preview", func(w http.ResponseWriter, r *http.Request) {
		var in previewInput
		if !decodeOptional(w, r, &in) {
			return
		}
		res, err := c.renderPreview(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, previewResponse{OverflowPx: res.OverflowPx, Warnings: res.Warnings, ImagePNG: res.PNG})
	})

	mux.HandleFunc("GET "+APIPrefix+"/baselines", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.listBaselines())
	})

	mux.HandleFunc("PUT "+APIPrefix+"/baselines/{name}", func(w http.ResponseWriter, r *http.Request) {
		var in saveBaselineInput
		if !decodeOptional(w, r, &in) {
			return
		}
		in.Name = r.PathValue("name")
		res, err := c.saveBaseline(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, saveBaselineResponse{Baseline: res.Baseline, Warnings: res.Warnings, ImagePNG: res.PNG})
	})

	mux.HandleFunc("DELETE "+APIPrefix+"/baselines/{name}", func(w http.ResponseWriter, r *http.Request) {
		res, err := c.deleteBaseline(baselineNameInput{Name: r.PathValue("name")})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST "+APIPrefix+"/baselines/{name}/activate", func(w http.ResponseWriter, r *http.Request) {
		res, err := c.activateBaseline(baselineNameInput{Name: r.PathValue("name")})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pushResponse{Status: res.Status, ImagePNG: res.PNG})
	})

	mux.HandleFunc("GET "+APIPrefix+"/settings", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.getSettings())
	})

	mux.HandleFunc("PATCH "+APIPrefix+"/settings", func(w http.ResponseWriter, r *http.Request) {
		var in settingsInput
		if !decodeOptional(w, r, &in) {
			return
		}
		res, err := c.setSettings(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET "+APIPrefix+"/schedule", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.getSchedule())
	})

	mux.HandleFunc("PUT "+APIPrefix+"/schedule", func(w http.ResponseWriter, r *http.Request) {
		var in scheduleInput
		if !decodeOptional(w, r, &in) {
			return
		}
		res, err := c.setSchedule(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET "+APIPrefix+"/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.status())
	})

	mux.HandleFunc("GET "+APIPrefix+"/display", func(w http.ResponseWriter, _ *http.Request) {
		data, err := c.display()
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	})
}

// decodeOptional decodes a JSON body into v if there is one. On a malformed
// body it writes a 400 and returns false.
func decodeOptional(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(r.Body).Decode(v)
	if err == nil || errors.Is(err, io.EOF) {
		return true
	}
	writeError(w, &argError{"invalid JSON body: " + err.Error()})
	return false
}

// pushResponse is returned by successful pushes. ImagePNG is base64 in JSON.
type pushResponse struct {
	Status   status `json:"status"`
	ImagePNG []byte `json:"image_png"`
}

// previewResponse is the render_preview result. ImagePNG is the content at
// its natural height.
type previewResponse struct {
	OverflowPx int      `json:"overflow_px"`
	Warnings   []string `json:"warnings"`
	ImagePNG   []byte   `json:"image_png"`
}

// saveBaselineResponse is the save_baseline result.
type saveBaselineResponse struct {
	Baseline baselineSummary `json:"baseline"`
	Warnings []string        `json:"warnings"`
	ImagePNG []byte          `json:"image_png"`
}

// errorResponse is the REST error body.
type errorResponse struct {
	Error      string `json:"error"`
	OverflowPx int    `json:"overflow_px,omitempty"`
	PreviewPNG []byte `json:"preview_png,omitempty"`
}

func writeError(w http.ResponseWriter, err error) {
	var (
		arg *argError
		ovf *overflowError
		nf  *notFoundError
		te  *templateError
	)
	switch {
	case errors.As(err, &te):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: te.Error()})
	case errors.As(err, &nf):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: nf.Error()})
	case errors.As(err, &ovf):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{
			Error: ovf.Error(), OverflowPx: ovf.OverflowPx, PreviewPNG: ovf.Preview,
		})
	case errors.As(err, &arg):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: arg.Error()})
	default:
		log.Printf("daemon: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
