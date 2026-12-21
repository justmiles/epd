package daemon

import (
	"encoding/json"
	"errors"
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

// pushResponse is returned by successful pushes. ImagePNG is base64 in JSON.
type pushResponse struct {
	Status   status `json:"status"`
	ImagePNG []byte `json:"image_png"`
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
	)
	switch {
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
