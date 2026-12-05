package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseSubscriptionUserinfo(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   SubscriptionInfo
	}{
		{
			name:   "full",
			header: "upload=123; download=456; total=789; expire=1700000000",
			want:   SubscriptionInfo{Upload: 123, Download: 456, Total: 789, Expire: 1700000000},
		},
		{
			name:   "spaces and case",
			header: " Upload = 1 ; DOWNLOAD=2; Total=3; Expire=4 ",
			want:   SubscriptionInfo{Upload: 1, Download: 2, Total: 3, Expire: 4},
		},
		{
			name:   "empty",
			header: "",
			want:   SubscriptionInfo{},
		},
		{
			name:   "malformed fields",
			header: "upload=abc; download=5; total; expire=42.9",
			want:   SubscriptionInfo{Download: 5, Expire: 42},
		},
		{
			name:   "unknown keys",
			header: "foo=1; total=10",
			want:   SubscriptionInfo{Total: 10},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := parseSubscriptionUserinfo(test.header); got != test.want {
				t.Fatalf("parseSubscriptionUserinfo(%q) = %+v, want %+v", test.header, got, test.want)
			}
		})
	}
}

func TestProfileUpdateDue(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	interval := 24 * time.Hour
	url := "https://example.com/sub"
	tests := []struct {
		name    string
		profile Profile
		want    bool
	}{
		{"no url", Profile{Updated: now.Add(-48 * time.Hour)}, false},
		{"never updated", Profile{URL: url}, true},
		{"fresh", Profile{URL: url, Updated: now.Add(-23 * time.Hour)}, false},
		{"stale", Profile{URL: url, Updated: now.Add(-25 * time.Hour)}, true},
		{"boundary", Profile{URL: url, Updated: now.Add(-24 * time.Hour)}, true},
		{"future timestamp", Profile{URL: url, Updated: now.Add(time.Hour)}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := profileUpdateDue(test.profile, interval, now); got != test.want {
				t.Fatalf("profileUpdateDue(%+v) = %v, want %v", test.profile, got, test.want)
			}
		})
	}
}

func TestProfileIndexMetadataRoundTrip(t *testing.T) {
	dir := t.TempDir()
	profilesDir := filepath.Join(dir, "profiles")
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	updated := time.Date(2026, 5, 1, 10, 30, 0, 0, time.UTC)
	info := SubscriptionInfo{Upload: 123, Download: 456, Total: 789, Expire: 1700000000}
	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	application.profileIndex = profileIndex{Entries: map[string]profileEntry{
		"demo": {URL: "https://example.com/sub", Updated: updated, SubscriptionInfo: info},
	}}
	if err := application.saveProfileIndexLocked(); err != nil {
		t.Fatal(err)
	}
	loaded := loadProfileIndex(application.profileIndexPath)
	entry, ok := loaded.Entries["demo"]
	if !ok {
		t.Fatal("saved profile metadata is missing")
	}
	if entry.URL != "https://example.com/sub" || !entry.Updated.Equal(updated) || entry.SubscriptionInfo != info {
		t.Fatalf("loaded metadata = %+v", entry)
	}

	if err := os.WriteFile(filepath.Join(profilesDir, "demo.yaml"), []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	application.profileIndex = loaded
	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].SubscriptionInfo != info {
		t.Fatalf("profiles = %+v", profiles)
	}
}

func TestProfileIndexWithoutMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	legacy := `{"entries":{"legacy":{"url":"https://example.com/sub","updated":"2026-01-02T03:04:05Z"}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	index := loadProfileIndex(path)
	entry, ok := index.Entries["legacy"]
	if !ok {
		t.Fatal("legacy entry is missing")
	}
	if entry.URL != "https://example.com/sub" || entry.Updated.IsZero() {
		t.Fatalf("legacy entry = %+v", entry)
	}
	if entry.SubscriptionInfo != (SubscriptionInfo{}) {
		t.Fatalf("legacy entry gained metadata: %+v", entry.SubscriptionInfo)
	}
}

func TestProfileMetadataMergesAcrossInstances(t *testing.T) {
	dataDir := t.TempDir()
	first, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := first.saveProfileMetadata("one", "https://one.example/sub", time.Now(), SubscriptionInfo{}); err != nil {
		t.Fatal(err)
	}
	if err := second.saveProfileMetadata("two", "https://two.example/sub", time.Now(), SubscriptionInfo{}); err != nil {
		t.Fatal(err)
	}
	index := loadProfileIndex(filepath.Join(dataDir, "profiles.json"))
	if len(index.Entries) != 2 {
		t.Fatalf("entries = %+v", index.Entries)
	}
}
