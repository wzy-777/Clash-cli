package catalog

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MaxLabelLength mirrors the Flutter name input limit.
const MaxLabelLength = 64

var (
	idPattern           = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	labelCounterPattern = regexp.MustCompile(`\((\d{1,9})\)$`)
)

func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

func NewID() string {
	var buffer [8]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		binary.BigEndian.PutUint64(buffer[:], uint64(time.Now().UnixNano()))
	}
	return hex.EncodeToString(buffer[:])
}

// UniqueLabel applies the same trimming, length cap, and "(2)"-style suffixing
// Flutter uses, so migrated and new labels stay unique without changing names.
func UniqueLabel(name, fallback string, taken func(string) bool) string {
	label := truncateLabel(strings.TrimSpace(firstValid(name, fallback)))
	if !taken(label) {
		return label
	}
	stem := label
	start := 1
	if match := labelCounterPattern.FindStringSubmatch(label); match != nil {
		stem = label[:len(label)-len(match[0])]
		if value, err := strconv.Atoi(match[1]); err == nil {
			start = value + 1
		}
	}
	for index := start; ; index++ {
		suffix := "(" + strconv.Itoa(index) + ")"
		candidate := truncateTo(stem, MaxLabelLength-len(suffix)) + suffix
		if !taken(candidate) {
			return candidate
		}
	}
}

func (s *Store) UniqueProfileLabel(name, fallback, exceptID string) string {
	return UniqueLabel(name, fallback, func(label string) bool {
		for index := range s.Profiles {
			profile := &s.Profiles[index]
			if profile.ID != exceptID && profile.Label == label {
				return true
			}
		}
		return false
	})
}

func (s *Store) UniqueRuleProviderLabel(name, fallback, exceptID string) string {
	return UniqueLabel(name, fallback, func(label string) bool {
		for index := range s.RuleProviders {
			provider := &s.RuleProviders[index]
			if provider.ID != exceptID && provider.Label == label {
				return true
			}
		}
		return false
	})
}

func legacyProfileID(stem string) string {
	if ValidID(stem) {
		return stem
	}
	sum := md5.Sum([]byte(stem))
	return "legacy-" + hex.EncodeToString(sum[:])
}

func uniqueLegacyID(stem, fileName string, taken map[string]bool) string {
	id := legacyProfileID(stem)
	if !taken[id] {
		return id
	}
	for index := 1; ; index++ {
		sum := md5.Sum([]byte(strconv.Itoa(index) + "/" + fileName))
		candidate := "legacy-" + hex.EncodeToString(sum[:])
		if !taken[candidate] {
			return candidate
		}
	}
}

func firstValid(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncateLabel(label string) string {
	return strings.TrimSpace(truncateTo(label, MaxLabelLength))
}

func truncateTo(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func filepathToSlash(value string) string {
	return strings.ReplaceAll(value, `\`, "/")
}

func trimExtension(name string) string {
	if index := strings.LastIndexByte(name, '.'); index >= 0 {
		return name[:index]
	}
	return name
}
