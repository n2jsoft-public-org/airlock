package main

import (
	"testing"

	"github.com/n2jsoft-public-org/airlock/internal/ui"
)

func TestWithAppSection(t *testing.T) {
	groups := []ui.SettingsGroup{
		{ID: "general", Rows: []ui.SettingsRow{{Name: "language"}}},
		{ID: "aws", Rows: []ui.SettingsRow{{Name: "aws.region"}}},
	}
	got := withAppSection(groups, true)
	if len(got) != 2 || got[0].ID != "app" || got[1].ID != "aws" {
		t.Fatalf("sections = %+v, want app then aws (general emptied)", got)
	}
	rows := got[0].Rows
	if len(rows) != 2 || rows[0].Name != "language" || rows[1].Name != startAtLoginKey || rows[1].Value != "true" {
		t.Fatalf("app rows = %+v, want language then start at login on", rows)
	}
}
