package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"iter"
	"net/http"
	"strconv"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// Leave room for the page envelope below the Connect host's response limit.
const readPageBudget = routesapi.MaxModuleBody * 3 / 4

type ReadPage struct {
	Items      []json.RawMessage `json:"items"`
	NextOffset *int              `json:"next_offset,omitempty"`
	Prefix     string            `json:"prefix,omitempty"`
}

func ReadPageOffset(w http.ResponseWriter, r *http.Request) (offset int, paged bool, ok bool) {
	query := r.URL.Query()
	if !query.Has("offset") {
		return 0, false, true
	}
	offset, err := strconv.Atoi(query.Get("offset"))
	prefix := query.Get("prefix")
	_, prefixErr := hex.DecodeString(prefix)
	if err != nil || offset < 0 || (prefix != "" && (len(prefix) != 64 || prefixErr != nil || offset == 0)) {
		Problem(w, http.StatusBadRequest, "The page offset must be a nonnegative integer.")
		return 0, true, false
	}
	return offset, true, true
}

func WriteReadPage[T any](w http.ResponseWriter, r *http.Request, legacy any, offset int, paged bool, items iter.Seq[T]) {
	if !paged {
		data, err := json.Marshal(legacy)
		if err == nil && len(data) <= readPageBudget {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
			return
		}
	}
	page := ReadPage{Items: []json.RawMessage{}}
	index, size := 0, 0
	digest := sha256.New()
	expected := r.URL.Query().Get("prefix")
	for item := range items {
		if index == offset && expected != "" && expected != hex.EncodeToString(digest.Sum(nil)) {
			CodedProblem(w, 409, "READ_PAGE_CHANGED", "The data changed while loading pages. Refresh the view.")
			return
		}
		data, err := json.Marshal(item)
		if index < offset && err == nil {
			digest.Write(data)
			digest.Write([]byte{0})
			index++
			continue
		}
		if err != nil || len(data)+1 > readPageBudget {
			Problem(w, http.StatusServiceUnavailable, "A record could not fit in a response page.")
			return
		}
		if size+len(data)+1 > readPageBudget {
			page.NextOffset = &index
			page.Prefix = hex.EncodeToString(digest.Sum(nil))
			break
		}
		digest.Write(data)
		digest.Write([]byte{0})
		page.Items = append(page.Items, data)
		size += len(data) + 1
		index++
	}
	if expected != "" && index <= offset && (index != offset || expected != hex.EncodeToString(digest.Sum(nil))) {
		CodedProblem(w, 409, "READ_PAGE_CHANGED", "The data changed while loading pages. Refresh the view.")
		return
	}
	JSONResponse(w, page)
}
