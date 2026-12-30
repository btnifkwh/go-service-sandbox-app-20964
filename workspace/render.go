package main

import "time"

// opsZone is the operations timezone the service renders timestamps
// in for the on call rotation that reviews the catalog each morning.
var opsZone = time.FixedZone("OPS", 8*60*60)

// formatStamp renders one timestamp for API payloads.
func formatStamp(t time.Time) string {
	return t.In(opsZone).Format("2006-01-02T15:04:05-07:00")
}

// renderEntry produces the current record shape: identifier, title,
// region, summary, update stamp, negotiated image object and tags.
func renderEntry(entry Entry, profile clientProfile, requestedWidth int) map[string]any {
	width := negotiateWidth(requestedWidth)
	return map[string]any{
		"id":         entry.ID,
		"title":      entry.Title,
		"region":     entry.Region,
		"summary":    entry.Summary,
		"updated_at": formatStamp(entry.UpdatedAt),
		"image": map[string]any{
			"url":   imageURL(entry.ID, width),
			"width": width,
		},
		"tags": entry.Tags,
	}
}

// renderList wraps rendered records in the list envelope shared by
// every client class.
func renderList(items []map[string]any, nextCursor any, total int) map[string]any {
	if items == nil {
		items = []map[string]any{}
	}
	return map[string]any{
		"items":       items,
		"next_cursor": nextCursor,
		"page_size":   len(items),
		"total_hint":  total,
	}
}

// renderBookmark produces the bookmark payload returned by both the
// write path and the listing path.
func renderBookmark(mark Bookmark, replayed bool) map[string]any {
	return map[string]any{
		"bookmark_id": mark.ID,
		"entry_id":    mark.EntryID,
		"user_ref":    mark.UserRef,
		"note":        mark.Note,
		"created_at":  formatStamp(mark.CreatedAt),
		"replayed":    replayed,
	}
}

// renderBookmarkList wraps bookmarks in their listing envelope.
func renderBookmarkList(marks []Bookmark) map[string]any {
	items := make([]map[string]any, 0, len(marks))
	for _, mark := range marks {
		items = append(items, renderBookmark(mark, false))
	}
	return map[string]any{
		"items": items,
		"count": len(items),
	}
}
