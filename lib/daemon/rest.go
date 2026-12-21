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
	mux.HandleFunc("POST "+APIPrefix+"/screens/markdown", handle(func(r *http.Request) (pushResponse, error) {
		var in showMarkdownInput
		if err := decodeBody(r, &in); err != nil {
			return pushResponse{}, err
		}
		return pushed(c.showMarkdown(in))
	}))

	mux.HandleFunc("POST "+APIPrefix+"/screens/image", handle(func(r *http.Request) (pushResponse, error) {
		var in showImageInput
		if err := decodeBody(r, &in); err != nil {
			return pushResponse{}, err
		}
		return pushed(c.showImage(r.Context(), in))
	}))

	mux.HandleFunc("POST "+APIPrefix+"/screens/clear", withBody(func(_ *http.Request, in clearInput) (status, error) {
		return c.clear(in)
	}))

	mux.HandleFunc("GET "+APIPrefix+"/history", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.listHistory())
	})

	mux.HandleFunc("POST "+APIPrefix+"/history/{id}/reshow", withBody(func(r *http.Request, in reshowInput) (pushResponse, error) {
		in.ID = r.PathValue("id")
		return pushed(c.reshow(in))
	}))

	mux.HandleFunc("POST "+APIPrefix+"/baselines/preview", withBody(func(_ *http.Request, in previewInput) (previewResponse, error) {
		res, err := c.renderPreview(in)
		if err != nil {
			return previewResponse{}, err
		}
		return previewResponse{OverflowPx: res.OverflowPx, Warnings: res.Warnings, ImagePNG: res.PNG}, nil
	}))

	mux.HandleFunc("GET "+APIPrefix+"/baselines", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.listBaselines())
	})

	mux.HandleFunc("PUT "+APIPrefix+"/baselines/{name}", withBody(func(r *http.Request, in saveBaselineInput) (saveBaselineResponse, error) {
		in.Name = r.PathValue("name")
		res, err := c.saveBaseline(in)
		if err != nil {
			return saveBaselineResponse{}, err
		}
		return saveBaselineResponse{Baseline: res.Baseline, Warnings: res.Warnings, ImagePNG: res.PNG}, nil
	}))

	mux.HandleFunc("DELETE "+APIPrefix+"/baselines/{name}", handle(func(r *http.Request) (baselineList, error) {
		return c.deleteBaseline(baselineNameInput{Name: r.PathValue("name")})
	}))

	mux.HandleFunc("POST "+APIPrefix+"/baselines/{name}/activate", handle(func(r *http.Request) (pushResponse, error) {
		return pushed(c.activateBaseline(baselineNameInput{Name: r.PathValue("name")}))
	}))

	mux.HandleFunc("GET "+APIPrefix+"/settings", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.getSettings())
	})

	mux.HandleFunc("PATCH "+APIPrefix+"/settings", withBody(func(_ *http.Request, in settingsInput) (settingsView, error) {
		return c.setSettings(in)
	}))

	mux.HandleFunc("GET "+APIPrefix+"/schedule", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.getSchedule())
	})

	mux.HandleFunc("PUT "+APIPrefix+"/schedule", withBody(func(_ *http.Request, in scheduleInput) (scheduleView, error) {
		return c.setSchedule(in)
	}))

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

// handle adapts a core operation to a REST handler: it writes op's result
// as a 200 JSON body, or its error via writeError.
func handle[Out any](op func(r *http.Request) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := op(r)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// withBody is handle for operations taking an optional JSON body.
func withBody[In, Out any](op func(r *http.Request, in In) (Out, error)) http.HandlerFunc {
	return handle(func(r *http.Request) (Out, error) {
		var in In
		if err := decodeOptional(r, &in); err != nil {
			var zero Out
			return zero, err
		}
		return op(r, in)
	})
}

// pushed converts a push result to its REST response.
func pushed(res *shown, err error) (pushResponse, error) {
	if err != nil {
		return pushResponse{}, err
	}
	return pushResponse{Status: res.Status, ImagePNG: res.PNG}, nil
}

// decodeBody decodes a required JSON body into v.
func decodeBody(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return &argError{"invalid JSON body: " + err.Error()}
	}
	return nil
}

// decodeOptional decodes a JSON body into v if there is one.
func decodeOptional(r *http.Request, v any) error {
	err := json.NewDecoder(r.Body).Decode(v)
	if err == nil || errors.Is(err, io.EOF) {
		return nil
	}
	return &argError{"invalid JSON body: " + err.Error()}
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
