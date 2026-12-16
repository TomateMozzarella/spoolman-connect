package main

import (
	"encoding/json"
	"iter"
	"net/http"
	"strconv"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// Leave room for the page envelope below the Connect host's response limit.
const readPageBudget = routesapi.MaxModuleBody * 3 / 4

type readPage struct {
	Items      []json.RawMessage `json:"items"`
	NextOffset *int              `json:"next_offset,omitempty"`
}

func readPageOffset(w http.ResponseWriter, r *http.Request) (offset int, paged bool, ok bool) {
	query := r.URL.Query()
	if !query.Has("offset") {
		return 0, false, true
	}
	offset, err := strconv.Atoi(query.Get("offset"))
	if err != nil || offset < 0 {
		problem(w, http.StatusBadRequest, "The page offset must be a nonnegative integer.")
		return 0, true, false
	}
	return offset, true, true
}

func writeReadPage[T any](w http.ResponseWriter, legacy any, offset int, paged bool, items iter.Seq[T]) {
	if !paged {
		data, err := json.Marshal(legacy)
		if err == nil && len(data) <= readPageBudget {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
			return
		}
	}
	page := readPage{Items: []json.RawMessage{}}
	index, size := 0, 0
	for item := range items {
		if index < offset {
			index++
			continue
		}
		data, err := json.Marshal(item)
		if err != nil || len(data)+1 > readPageBudget {
			problem(w, http.StatusServiceUnavailable, "A record could not fit in a response page.")
			return
		}
		if size+len(data)+1 > readPageBudget {
			page.NextOffset = &index
			break
		}
		page.Items = append(page.Items, data)
		size += len(data) + 1
		index++
	}
	jsonResponse(w, page)
}
