package history

import (
	"strings"
	"testing"
)

const lastFMHeader = "uts,utc_time,artist,artist_mbid,album,album_mbid,track,track_mbid\n"

func TestParseLastFM(t *testing.T) {
	in := lastFMHeader +
		`"1796786389","09 Dec 2026, 03:19","(G)I‐DLE","","I burn","","MOON",""` + "\n" +
		`"1796786116","09 Dec 2026, 03:15","Eminem","mbid","Rap God - Single","","Rap God",""` + "\n"

	plays, skipped, err := ParseLastFM(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 0 {
		t.Errorf("skipped = %d, want 0", skipped)
	}
	if len(plays) != 2 {
		t.Fatalf("plays = %d, want 2", len(plays))
	}
	got := plays[0]
	want := Play{StartedAt: 1796786389, Artist: "(G)I‐DLE", Title: "MOON", Album: "I burn"}
	if got != want {
		t.Errorf("first play = %+v, want %+v", got, want)
	}
	if plays[1].StartedAt != 1796786116 || plays[1].Title != "Rap God" {
		t.Errorf("second play = %+v", plays[1])
	}
}

func TestParseLastFMWithoutHeader(t *testing.T) {
	in := `"1700000000","21 Nov 2023, 22:13","Ado","","Kyougen","","Usseewa",""` + "\n"
	plays, _, err := ParseLastFM(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(plays) != 1 {
		t.Fatalf("plays = %d, want 1", len(plays))
	}
	if plays[0].Artist != "Ado" || plays[0].Title != "Usseewa" {
		t.Errorf("play = %+v", plays[0])
	}
}

// A byte-order mark and a reordered header are both things a spreadsheet round
// trip can produce; neither may turn the whole import into zero plays.
func TestParseLastFMBOMAndColumnOrder(t *testing.T) {
	in := bom + "track,uts,artist,album\nSong,1700000001,Artist,Album\n"
	plays, _, err := ParseLastFM(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(plays) != 1 || plays[0].Title != "Song" || plays[0].StartedAt != 1700000001 {
		t.Fatalf("plays = %+v", plays)
	}
}

func TestParseLastFMSkipsBadRows(t *testing.T) {
	in := lastFMHeader +
		`"0","","X","","","","Y",""` + "\n" + // no timestamp
		`"abc","","X","","","","Y",""` + "\n" + // not a number
		`"1700000000","","","","","","",""` + "\n" + // no artist or title
		`"1700000002","","Ado","","","","Usseewa",""` + "\n" + // the good one
		`short` + "\n" // truncated line

	plays, skipped, err := ParseLastFM(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(plays) != 1 || plays[0].Artist != "Ado" || plays[0].Title != "Usseewa" {
		t.Fatalf("plays = %+v", plays)
	}
	if skipped != 4 {
		t.Errorf("skipped = %d, want 4", skipped)
	}
}

func TestParseLastFMRequiresHeaderColumns(t *testing.T) {
	in := "when,who,what\n1700000000,Ado,Usseewa\n"
	plays, _, err := ParseLastFM(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	// Without a recognised header the positional layout applies, and the
	// timestamp sits in column 0 only by luck. Nothing to assert beyond not
	// crashing: the row is read as uts/artist/track positions.
	if len(plays) != 0 {
		t.Errorf("plays = %+v, want none (artist column is 'who')", plays)
	}
}
