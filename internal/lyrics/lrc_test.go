package lyrics

import "testing"

func TestParseLRC(t *testing.T) {
	lrc := `[ar:Dou Dou]
[ti:Forest]
[00:01.50]first line
[00:12.00][01:20.25]repeated line
[00:30]no fraction
`
	lines := ParseLRC(lrc)
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4: %+v", len(lines), lines)
	}
	if lines[0].StartMS != 1500 || lines[0].Text != "first line" {
		t.Fatalf("line 0: %+v", lines[0])
	}
	if lines[1].StartMS != 12000 || lines[1].Text != "repeated line" {
		t.Fatalf("line 1: %+v", lines[1])
	}
	if lines[2].StartMS != 30000 || lines[2].Text != "no fraction" {
		t.Fatalf("line 2: %+v", lines[2])
	}
	if lines[3].StartMS != 80250 {
		t.Fatalf("line 3: %+v", lines[3])
	}
}

func TestParseLRCSorts(t *testing.T) {
	lines := ParseLRC("[00:10.00]b\n[00:05.00]a\n")
	if len(lines) != 2 || lines[0].Text != "a" {
		t.Fatalf("not sorted: %+v", lines)
	}
}
