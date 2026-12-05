package app

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

type SubscriptionInfo struct {
	Upload   int64 `json:"upload,omitempty"`
	Download int64 `json:"download,omitempty"`
	Total    int64 `json:"total,omitempty"`
	Expire   int64 `json:"expire,omitempty"`
}

type ProfileUpdateOutcome struct {
	Name    string  `json:"name"`
	Profile Profile `json:"profile"`
	Err     error   `json:"-"`
}

func parseSubscriptionUserinfo(value string) SubscriptionInfo {
	var info SubscriptionInfo
	for _, field := range strings.Split(value, ";") {
		key, raw, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		count, ok := parseCount(strings.TrimSpace(raw))
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "upload":
			info.Upload = count
		case "download":
			info.Download = count
		case "total":
			info.Total = count
		case "expire":
			info.Expire = count
		}
	}
	return info
}

func parseCount(value string) (int64, bool) {
	if count, err := strconv.ParseInt(value, 10, 64); err == nil {
		return count, true
	}
	decimal, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(decimal) || math.IsInf(decimal, 0) {
		return 0, false
	}
	return int64(decimal), true
}

func profileUpdateDue(profile Profile, interval time.Duration, now time.Time) bool {
	if profile.URL == "" {
		return false
	}
	if profile.Updated.IsZero() {
		return true
	}
	return now.Sub(profile.Updated) >= interval
}

// DueProfiles keeps the global auto-update setting as a master switch for
// compatibility while each profile decides its own eligibility and interval.
func (a *App) DueProfiles(now time.Time) []Profile {
	settings := a.GetSettings()
	if !settings.AutoUpdate {
		return []Profile{}
	}
	profiles, err := a.ListProfiles()
	if err != nil {
		return []Profile{}
	}
	due := make([]Profile, 0, len(profiles))
	for _, profile := range profiles {
		if profile.URL == "" || !profile.AutoUpdate {
			continue
		}
		interval := settings.UpdateInterval
		if ValidUpdateInterval(profile.AutoUpdateInterval) {
			interval = profile.AutoUpdateInterval
		}
		if profileUpdateDue(profile, time.Duration(interval)*time.Hour, now) {
			due = append(due, profile)
		}
	}
	return due
}

func (a *App) UpdateProfiles(names []string, concurrency int) []ProfileUpdateOutcome {
	outcomes := make([]ProfileUpdateOutcome, len(names))
	if len(names) == 0 {
		return outcomes
	}
	if concurrency <= 0 {
		concurrency = 4
	}
	if concurrency > len(names) {
		concurrency = len(names)
	}
	jobs := make(chan int)
	var workers sync.WaitGroup
	workers.Add(concurrency)
	for worker := 0; worker < concurrency; worker++ {
		go func() {
			defer workers.Done()
			for index := range jobs {
				profile, err := a.UpdateProfile(names[index])
				outcomes[index] = ProfileUpdateOutcome{
					Name:    firstNonEmpty(profile.Name, names[index]),
					Profile: profile,
					Err:     err,
				}
			}
		}()
	}
	for index := range names {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	return outcomes
}

func (a *App) UpdateAllProfiles(concurrency int) []ProfileUpdateOutcome {
	profiles, err := a.ListProfiles()
	if err != nil {
		return []ProfileUpdateOutcome{{Name: "", Err: err}}
	}
	names := make([]string, 0, len(profiles))
	for _, profile := range profiles {
		if profile.URL != "" {
			names = append(names, profile.Name)
		}
	}
	return a.UpdateProfiles(names, concurrency)
}
