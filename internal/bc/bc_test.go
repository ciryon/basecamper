package bc

import (
	"context"
	"errors"
	"testing"
)

func TestGuard(t *testing.T) {
	f := &Fake{RoomLines: map[int64][]Line{}}
	g := Guard(f, []int64{100})
	ctx := context.Background()

	if _, err := g.Post(ctx, Room{Kind: Campfire, ID: 1, BucketID: 100}, "ok", false, ""); err != nil {
		t.Fatalf("allowed project refused: %v", err)
	}
	for _, r := range []Room{
		{Kind: Campfire, ID: 2, BucketID: 200}, // other project
		{Kind: Ping, ID: 3, BucketID: 100},     // a ping, even with a matching ID
	} {
		if _, err := g.Post(ctx, r, "no", false, ""); !errors.Is(err, ErrReadOnly) {
			t.Errorf("room %+v: got %v, want ErrReadOnly", r, err)
		}
	}
	if len(f.Posted) != 1 {
		t.Errorf("guard let %d posts through, want 1: %v", len(f.Posted), f.Posted)
	}
	// No allow list: everything goes.
	if _, err := Guard(f, nil).Post(ctx, Room{Kind: Ping, ID: 3}, "hi", false, ""); err != nil {
		t.Errorf("unrestricted post refused: %v", err)
	}
}

func TestFakePaging(t *testing.T) {
	f := &Fake{PageSize: 2, RoomLines: map[int64][]Line{1: {{ID: 1}, {ID: 2}, {ID: 3}}}}
	p1, more, _ := f.Lines(context.Background(), Room{ID: 1}, 1)
	if len(p1) != 2 || p1[0].ID != 2 || !more {
		t.Errorf("page 1 = %+v more=%v", p1, more)
	}
	p2, more, _ := f.Lines(context.Background(), Room{ID: 1}, 2)
	if len(p2) != 1 || p2[0].ID != 1 || more {
		t.Errorf("page 2 = %+v more=%v", p2, more)
	}
}
