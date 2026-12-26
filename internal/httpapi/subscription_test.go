package httpapi

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSubscriptionFilterPreservesEventsBeforeSubscribeWatermark(t *testing.T) {
	filter := newSubscriptionFilter()
	filter.update([]string{"alerts"}, 10)
	before := wsEvent{Sequence: 10, Data: map[string]any{"message": map[string]any{"channel": "other"}}}
	afterUnmatched := wsEvent{Sequence: 11, Data: map[string]any{"message": map[string]any{"channel": "other"}}}
	afterMatched := wsEvent{Sequence: 12, Data: map[string]any{"message": map[string]any{"channel": "alerts"}}}
	if !filter.matches(before) {
		t.Fatal("event at or before subscribe watermark was filtered")
	}
	if filter.matches(afterUnmatched) {
		t.Fatal("event after subscribe watermark ignored channel filter")
	}
	if !filter.matches(afterMatched) {
		t.Fatal("matching channel event filtered")
	}
	filter.update(nil, 20)
	if !filter.matches(wsEvent{ID: uuid.New(), Sequence: 21, OccurredAt: time.Now(), Data: map[string]any{"message": map[string]any{"channel": "other"}}}) {
		t.Fatal("empty subscription should receive all channels")
	}
}
