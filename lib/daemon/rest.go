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
	)
	switch {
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
