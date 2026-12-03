package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

//go:fix inline
func ptr(s string) *string { return new(s) }

func names(rs []release) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, r.Name)
	}
	return out
}

func TestNewerCycles(t *testing.T) {
	const today = "2026-12-03"

	postgres := []release{
		{Name: "20", ReleaseDate: "2027-09-01"},
		{Name: "19", ReleaseDate: "2026-11-19"},
		{Name: "18", ReleaseDate: "2025-09-25"},
		{Name: "9.6", ReleaseDate: "2016-09-29"},
	}
	require.Equal(t, []string{"19"}, names(newerCycles(postgres, "18", 1, anyRelease, today)))
	require.Empty(t, newerCycles(postgres, "19", 1, anyRelease, today))

	mariadb := []release{
		{Name: "13.1", ReleaseDate: "2026-11-21"},
		{Name: "12.3", ReleaseDate: "2026-05-28", IsLts: true},
		{Name: "11.8", ReleaseDate: "2025-06-04", IsLts: true},
	}
	require.Equal(t, []string{"13.1", "12.3"}, names(newerCycles(mariadb, "11.8", 2, anyRelease, today)))
	require.Equal(t, []string{"12.3"}, names(newerCycles(mariadb, "11.8", 2, ltsOnly, today)))

	node := []release{
		{Name: "28", ReleaseDate: "2027-04-20", IsLts: true, LtsFrom: new("2027-10-20")},
		{Name: "26", ReleaseDate: "2026-05-05", IsLts: true, LtsFrom: new("2026-10-28")},
		{Name: "25", ReleaseDate: "2025-10-15"},
		{Name: "24", ReleaseDate: "2025-05-06", IsLts: true, LtsFrom: new("2025-10-28")},
	}
	require.Equal(t, []string{"26"}, names(newerCycles(node, "24", 1, activeLTS, "2026-12-03")))
	require.Empty(t, newerCycles(node, "24", 1, activeLTS, "2026-10-27"))

	wordpress := []release{
		{Name: "8.1", ReleaseDate: "2026-11-01"},
		{Name: "8.0", ReleaseDate: "2026-07-01"},
		{Name: "7.1", ReleaseDate: "2026-04-01"},
	}
	require.Equal(t, []string{"8.1"}, names(newerCycles(wordpress, "7", 1, anyRelease, today)))
}

func TestTruncate(t *testing.T) {
	require.Equal(t, "1.6", truncate("1.6.1", 2))
	require.Equal(t, "1.6.1", truncate("1.6.1", 3))
	require.Equal(t, "18", truncate("18", 2))
}

func TestMaxVersion(t *testing.T) {
	require.Equal(t, "18", maxVersion(map[string]bool{"9": true, "18": true, "10": true}))
	require.Equal(t, "11.8", maxVersion(map[string]bool{"10.11": true, "11.8": true, "5.5": true}))
}

func TestDebianVersion(t *testing.T) {
	releases := []release{{Name: "13", Codename: new("Trixie")}, {Name: "12", Codename: new("Bookworm")}}
	v, err := debianVersion(releases, "trixie")
	require.NoError(t, err)
	require.Equal(t, "13", v)
	_, err = debianVersion(releases, "forky")
	require.Error(t, err)
}
