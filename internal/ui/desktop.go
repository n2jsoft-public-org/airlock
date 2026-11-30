package ui

import (
	"strings"

	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/jumphost"
	"github.com/n2jsoft-public-org/airlock/internal/mcpserve"
)

// The dashboards built outside this package (the desktop app) describe MCP calls in the TUI's words.

// QuerySubject names what call e was about: its database objects, Kubernetes resources or cache
// database.
func QuerySubject(e *mcpserve.ToolEvent) string { return querySubject(e) }

// QuerySummary sums call e up: its count and duration, or its failure.
func QuerySummary(e *mcpserve.ToolEvent) string {
	if e.Error != "" {
		return i18n.T("ui.ssm_mcp_queries.failed") + " · " + formatQueryDuration(e.Duration)
	}
	parts := []string{queryCount(e), formatQueryDuration(e.Duration)}
	if e.Truncated {
		parts = append(parts, i18n.T("ui.hint.truncated"))
	}
	return strings.Join(parts, " · ")
}

// TypeCard is a card of the wizard's Type step, in the user's language.
type TypeCard struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

// WizardTypes are the cards of the wizard's Type step (jumphostWizardModel.typeOptions): the AWS
// types, direct databases when there is a store, Docker when docker is installed; disabled modules
// have none.
func WizardTypes(runner JumphostDiscovery, databases DirectDatabaseStore, docker jumphost.DockerContainers) []TypeCard {
	m := jumphostWizardModel{runner: runner, databases: databases, docker: docker}
	options := m.typeOptions()
	cards := make([]TypeCard, 0, len(options))
	for _, option := range options {
		cards = append(cards, TypeCard{Name: option.name, Title: i18n.T(option.titleKey), Desc: i18n.T(option.descKey)})
	}
	return cards
}

// Region is an AWS region the region picker offers.
type Region struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Keywords string `json:"keywords,omitempty"`
}

// AWSRegions are the regions of the region picker, Europe first.
func AWSRegions() []Region {
	regions := make([]Region, 0, len(awsRegions))
	for _, r := range awsRegions {
		regions = append(regions, Region{Code: r.code, Name: r.name, Keywords: r.keywords})
	}
	return regions
}

// LooksLikeRegionCode reports whether code is shaped like an AWS region code, listed or not.
func LooksLikeRegionCode(code string) bool { return looksLikeRegionCode(code) }

// SettingsScreen is the Settings screen in plain words: its sections, in the TUI's order, and each
// setting with its value, source and how it is edited.
type SettingsScreen struct {
	Path         string          `json:"path"`
	Organization string          `json:"organization,omitempty"`
	Clients      []string        `json:"clients,omitempty"`
	Sections     []SettingsGroup `json:"sections"`
}

// SettingsGroup is a section of the Settings screen.
type SettingsGroup struct {
	ID    string        `json:"id"`
	Title string        `json:"title"`
	Rows  []SettingsRow `json:"rows"`
	// Module tells a modules.* section; Off, that its module is turned off.
	Module bool `json:"module,omitempty"`
	Off    bool `json:"off,omitempty"`
}

// SettingsRow is a setting of the Settings screen.
type SettingsRow struct {
	Name         string          `json:"name"`
	Label        string          `json:"label"`
	Description  string          `json:"description"`
	Value        string          `json:"value"`
	Summary      string          `json:"summary"`
	Source       string          `json:"source"`
	SourceTone   string          `json:"sourceTone,omitempty"`
	OverriddenBy string          `json:"overriddenBy,omitempty"`
	Kind         string          `json:"kind"`
	Options      []SettingOption `json:"options,omitempty"`
	FromFile     bool            `json:"fromFile,omitempty"`
	Optional     bool            `json:"optional,omitempty"`
	Locked       bool            `json:"locked,omitempty"`
	NextLaunch   bool            `json:"nextLaunch,omitempty"`
}

var settingKindNames = map[SettingKind]string{
	KindText: "text", KindToggle: "toggle", KindChoice: "choice", KindRegion: "region", KindDuration: "duration",
	KindTag: "tag", KindPort: "port", KindClients: "clients", KindEnvironments: "environments",
}

// DescribeSettings lays snapshot out as the TUI's Settings screen does (settingsSections,
// settingSummary, settingRow).
func DescribeSettings(snapshot *SettingsSnapshot) SettingsScreen {
	screen := SettingsScreen{Path: snapshot.Path, Organization: snapshot.Organization}
	for _, c := range snapshot.DetectedClients {
		screen.Clients = append(screen.Clients, string(c))
	}
	for _, section := range settingsSections(snapshot.Settings) {
		group := SettingsGroup{ID: section.id, Title: settingsSectionTitle(section.id), Module: strings.HasPrefix(section.id, "modules.")}
		for _, idx := range section.rows {
			view := snapshot.Settings[idx]
			if view.Name == section.id+".enabled" && view.Value == "false" {
				group.Off = true
			}
			row := SettingsRow{
				Name: view.Name, Label: settingLabel(view), Description: view.Description, Value: view.Value,
				Summary: settingSummary(view), OverriddenBy: view.OverriddenBy, Kind: settingKindNames[view.Kind],
				Options: view.Options, FromFile: view.FromFile, Optional: view.Optional, Locked: view.Locked, NextLaunch: view.NextLaunch,
				Source: i18n.T("ui.settings.source_default"),
			}
			switch {
			case view.Locked:
				row.Source, row.SourceTone = i18n.T("ui.settings.source_locked"), "busy"
			case view.FromOrganization:
				row.Source = i18n.T("ui.settings.source_organization")
			case view.FromFile:
				row.Source = i18n.T("ui.hint.file")
			}
			group.Rows = append(group.Rows, row)
		}
		screen.Sections = append(screen.Sections, group)
	}
	return screen
}
