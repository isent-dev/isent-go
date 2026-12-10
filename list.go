package isent

import (
	"iter"
	"net/url"
	"strconv"
)

// List is a list as the API returns it: one page, newest first, for the paginated operations (HasMore says whether
// more follow), or every item for the others (HasMore is always false).
type List[T any] struct {
	// Object is always "list".
	Object string `json:"object"`
	// HasMore says more items follow: pass the last item's ID as After, or use the All iterator.
	HasMore bool `json:"has_more"`
	Data    []T  `json:"data"`
}

// pageQuery is the query of a paginated list: limit (when not 0) and after (when not empty).
func pageQuery(limit int, after string) url.Values {
	q := url.Values{}
	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if after != "" {
		q.Set("after", after)
	}
	return q
}

// paginate yields every item from page after page: ?after=<last id> while has_more. It stops at the first error,
// which it yields with the zero item; breaking out of the loop stops fetching.
func paginate[T any](after string, id func(T) string, page func(after string) (*List[T], error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		cursor := after
		for {
			list, err := page(cursor)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, item := range list.Data {
				if !yield(item, nil) {
					return
				}
			}
			if !list.HasMore || len(list.Data) == 0 {
				return
			}
			// A cursor that does not move would loop forever.
			next := id(list.Data[len(list.Data)-1])
			if next == "" || next == cursor {
				return
			}
			cursor = next
		}
	}
}
