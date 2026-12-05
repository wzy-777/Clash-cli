package app

import "testing"

func TestAcceptDisclaimerPersistsVersion(t *testing.T) {
	dir := t.TempDir()
	settings, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.AcceptedDisclaimerVersion != 0 {
		t.Fatalf("initial accepted version = %d", settings.AcceptedDisclaimerVersion)
	}
	if _, err := AcceptDisclaimer(dir, ""); err != nil {
		t.Fatal(err)
	}
	settings, err = LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.AcceptedDisclaimerVersion != DisclaimerVersion {
		t.Fatalf("accepted version = %d", settings.AcceptedDisclaimerVersion)
	}
}

func TestAcceptDisclaimerKeepsLanguage(t *testing.T) {
	dir := t.TempDir()
	if _, err := AcceptDisclaimer(dir, "zh"); err != nil {
		t.Fatal(err)
	}
	settings, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Language != "zh" {
		t.Fatalf("language = %q", settings.Language)
	}
}

func TestAppAcceptDisclaimer(t *testing.T) {
	application := newTestApplication(t)
	if application.DisclaimerAccepted() {
		t.Fatal("fresh app reports the disclaimer as accepted")
	}
	if err := application.AcceptDisclaimer(); err != nil {
		t.Fatal(err)
	}
	if !application.DisclaimerAccepted() {
		t.Fatal("app did not record the acceptance")
	}
	reopened, err := New(application.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if !reopened.DisclaimerAccepted() {
		t.Fatal("acceptance was not persisted")
	}
}
