package catalog

import (
	"regexp"
	"strings"
	"testing"
)

func TestNewID(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{16}$`)
	seen := map[string]bool{}
	for index := 0; index < 128; index++ {
		id := NewID()
		if !pattern.MatchString(id) {
			t.Fatalf("id = %q", id)
		}
		if !ValidID(id) {
			t.Fatalf("id %q is not valid", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestValidID(t *testing.T) {
	valid := []string{"a", "A1", "file.name", "a_b-c", strings.Repeat("a", 64)}
	for _, id := range valid {
		if !ValidID(id) {
			t.Fatalf("%q is invalid", id)
		}
	}
	invalid := []string{"", "-a", ".a", "_a", "a b", "a/b", strings.Repeat("a", 65)}
	for _, id := range invalid {
		if ValidID(id) {
			t.Fatalf("%q is valid", id)
		}
	}
}

func TestUniqueLabel(t *testing.T) {
	taken := map[string]bool{}
	if got := UniqueLabel("  Alpha  ", "fallback", func(label string) bool { return taken[label] }); got != "Alpha" {
		t.Fatalf("label = %q", got)
	}
	if got := UniqueLabel("", "fallback", func(label string) bool { return taken[label] }); got != "fallback" {
		t.Fatalf("fallback label = %q", got)
	}
	long := strings.Repeat("x", 80)
	taken[long[:64]] = true
	got := UniqueLabel(long, "fallback", func(label string) bool { return taken[label] })
	if len([]rune(got)) != MaxLabelLength || !strings.HasSuffix(got, "(1)") {
		t.Fatalf("long label = %q (%d runes)", got, len([]rune(got)))
	}
	taken = map[string]bool{"name": true}
	if got := UniqueLabel("name", "fallback", func(label string) bool { return taken[label] }); got != "name(1)" {
		t.Fatalf("label = %q", got)
	}
	taken["name(1)"] = true
	taken["name(2)"] = true
	if got := UniqueLabel("name", "fallback", func(label string) bool { return taken[label] }); got != "name(3)" {
		t.Fatalf("label = %q", got)
	}
	if got := UniqueLabel("name(2)", "fallback", func(label string) bool { return taken[label] }); got != "name(3)" {
		t.Fatalf("label = %q", got)
	}
}

func TestStoreUniqueProfileLabel(t *testing.T) {
	store := NewStore()
	store.Profiles = []Profile{
		{ID: "one", Label: "Name"},
		{ID: "two", Label: "Other"},
	}
	if got := store.UniqueProfileLabel("Name", "fallback", ""); got != "Name(1)" {
		t.Fatalf("label = %q", got)
	}
	if got := store.UniqueProfileLabel("Name", "fallback", "one"); got != "Name" {
		t.Fatalf("label = %q", got)
	}
	if got := store.UniqueRuleProviderLabel("Name", "fallback", ""); got != "Name" {
		t.Fatalf("provider label = %q", got)
	}
}

func TestLegacyProfileID(t *testing.T) {
	if got := legacyProfileID("plain.name-1"); got != "plain.name-1" {
		t.Fatalf("safe id = %q", got)
	}
	unsafe := legacyProfileID("my profile")
	if !strings.HasPrefix(unsafe, "legacy-") || len(unsafe) != len("legacy-")+32 {
		t.Fatalf("unsafe id = %q", unsafe)
	}
	if unsafe != legacyProfileID("my profile") {
		t.Fatal("legacy id is not deterministic")
	}
	if unsafe == legacyProfileID("other profile") {
		t.Fatal("different stems produced the same id")
	}
}

func TestOrderingNormalizationAndMoves(t *testing.T) {
	store := NewStore()
	store.Profiles = []Profile{
		{ID: "late", Order: 5},
		{ID: "early", Order: 1},
		{ID: "middle", Order: 3},
	}
	store.Groups = map[string][]Group{
		"p": {
			{ID: "g3", Order: 9},
			{ID: "g1", Order: 2},
			{ID: "g2", Order: 4},
		},
	}
	normalize(store)
	orderOfProfiles := []string{store.Profiles[0].ID, store.Profiles[1].ID, store.Profiles[2].ID}
	wantProfiles := []string{"early", "middle", "late"}
	for index := range wantProfiles {
		if orderOfProfiles[index] != wantProfiles[index] {
			t.Fatalf("profiles = %v, want %v", orderOfProfiles, wantProfiles)
		}
		if store.Profiles[index].Order != index {
			t.Fatalf("profile %d order = %d", index, store.Profiles[index].Order)
		}
	}
	groups := store.Groups["p"]
	if groups[0].ID != "g1" || groups[1].ID != "g2" || groups[2].ID != "g3" {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].Order != 0 || groups[1].Order != 1 || groups[2].Order != 2 {
		t.Fatalf("group orders = %+v", groups)
	}

	if !store.MoveProfile(0, 2) {
		t.Fatal("MoveProfile failed")
	}
	if store.Profiles[0].ID != "middle" || store.Profiles[2].ID != "early" {
		t.Fatalf("moved profiles = %+v", store.Profiles)
	}
	if store.Profiles[0].Order != 0 || store.Profiles[2].Order != 2 {
		t.Fatalf("profile orders = %+v", store.Profiles)
	}
	if !store.MoveGroup("p", 2, 0) {
		t.Fatal("MoveGroup failed")
	}
	if store.Groups["p"][0].ID != "g3" {
		t.Fatalf("moved groups = %+v", store.Groups["p"])
	}
	if store.MoveRule("missing", 0, 1) {
		t.Fatal("MoveRule accepted a missing profile")
	}
	if store.MoveProxy(0, 1) {
		t.Fatal("MoveProxy accepted an empty list")
	}
}

func TestNextOrder(t *testing.T) {
	items := []Profile{{Order: 0}, {Order: 4}, {Order: 2}}
	if got := NextOrder(items, func(item Profile) int { return item.Order }); got != 5 {
		t.Fatalf("next order = %d", got)
	}
	if got := NextOrder([]Profile(nil), func(item Profile) int { return item.Order }); got != 0 {
		t.Fatalf("empty next order = %d", got)
	}
}

func TestDialerHelpersAndMoves(t *testing.T) {
	store := NewStore()
	store.SetDialer("second", "b", "Group")
	store.SetDialer("first", "z", "DIRECT")
	store.SetDialer("first", "a", "Group")
	dialers := store.DialerList()
	if len(dialers) != 3 {
		t.Fatalf("dialers = %+v", dialers)
	}
	if dialers[0].ProfileID != "first" || dialers[0].ProxyID != "a" {
		t.Fatalf("dialers are not sorted: %+v", dialers)
	}
	store.DeleteDialer("first", "a")
	store.DeleteDialer("first", "z")
	if _, ok := store.Dialers["first"]; ok {
		t.Fatalf("empty dialer profile was kept: %+v", store.Dialers)
	}
	store.Rules = map[string][]Rule{
		"p": {{ID: "r1", Order: 0}, {ID: "r2", Order: 1}},
	}
	if !store.MoveRule("p", 0, 1) || store.Rules["p"][1].ID != "r1" {
		t.Fatalf("rules = %+v", store.Rules["p"])
	}
	store.RuleProviders = []RuleProvider{{ID: "rp1"}, {ID: "rp2"}}
	if !store.MoveRuleProvider(0, 1) || store.RuleProviders[1].ID != "rp1" {
		t.Fatalf("rule providers = %+v", store.RuleProviders)
	}
	if store.MoveRuleProvider(5, 0) {
		t.Fatal("MoveRuleProvider accepted an invalid index")
	}
}

func TestFindProfile(t *testing.T) {
	store := NewStore()
	store.Profiles = []Profile{
		{ID: "alpha-id", Label: "Alpha", Path: "profiles/legacy-name.yaml"},
		{ID: "custom", Label: "Custom", Type: ProfileTypeCustom},
	}
	for _, reference := range []string{"Alpha", "alpha-id", "legacy-name"} {
		profile := store.FindProfile(reference)
		if profile == nil || profile.ID != "alpha-id" {
			t.Fatalf("FindProfile(%q) = %+v", reference, profile)
		}
	}
	if profile := store.FindProfile("custom"); profile == nil || profile.ID != "custom" {
		t.Fatalf("FindProfile by id = %+v", profile)
	}
	if profile := store.FindProfile("missing"); profile != nil {
		t.Fatalf("FindProfile(missing) = %+v", profile)
	}
}
