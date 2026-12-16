package conf

import (
	"errors"
	"strings"
	"testing"
)

func TestBoxReport(t *testing.T) {
	in := BoxReport{ID: "abc123", Model: " Box\x00 X1 ", Version: strings.Repeat("v", 50), How: "weird", Code: -1, Name: "台"}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if in.Model != "Box X1" || len([]rune(in.Version)) != 32 || in.How != "" || in.Code != 0 || in.Name != "" {
		t.Fatalf("%+v", in)
	}
	for _, bad := range []BoxReport{{ID: ""}, {ID: "a/b"}, {ID: "ok", Channel: "../x"}} {
		if err := bad.Validate(); !errors.Is(err, ErrBadField) {
			t.Fatal(bad, err)
		}
	}
	in = BoxReport{ID: "a", Channel: "ch1", Name: "CCTV1", OK: true, How: "broadcast"}
	if in.Validate() != nil || in.Name != "CCTV1" || !in.OK || in.How != "broadcast" {
		t.Fatalf("%+v", in)
	}
}

func TestBoxNote(t *testing.T) {
	in := BoxNoteInput{Note: "  8102 房 "}
	if in.Validate() != nil || in.Note != "8102 房" {
		t.Fatal(in)
	}
	if err := (&BoxNoteInput{Note: strings.Repeat("房", 33)}).Validate(); !errors.Is(err, ErrNameTooLong) {
		t.Fatal(err)
	}
	if err := (&BoxNoteInput{Note: "a\tb"}).Validate(); !errors.Is(err, ErrBadField) {
		t.Fatal(err)
	}
}
