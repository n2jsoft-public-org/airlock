package ui

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
)

// maxReasonLines caps the agent's reason in the approval dialog.
const maxReasonLines = 3

// settleApprovals keeps the approval dialog on the oldest pending approval this view has not
// answered. It closes when that approval is gone (answered in another view, withdrawn, expired),
// and opens over the sessions list only: never over the wizard nor another dialog.
func (m ssmModel) settleApprovals() ssmModel {
	m = m.pruneAnswered()
	next := m.nextApproval()
	if m.mode == ssmModeApproval {
		if next != nil && next.ID == m.approvalID {
			return m
		}
		if !m.answered[m.approvalID] {
			m.notice = i18n.T("ui.ssm_approval.agent_request_was_answered")
		}
		m.mode = ssmModeSessions
		m.refreshViewport()
	}
	if next == nil || m.mode != ssmModeSessions || m.connLost != "" || m.quitting {
		return m
	}
	m.mode, m.approvalID, m.approvalChoice = ssmModeApproval, next.ID, sessions.Deny
	return m
}

// pruneAnswered forgets the answers whose approval is gone: IDs restart with the daemon, so a stale
// answer would hide a new approval, and the set must not grow for ever.
func (m ssmModel) pruneAnswered() ssmModel {
	if len(m.answered) == 0 {
		return m
	}
	kept := make(map[sessions.ApprovalID]bool, len(m.answered))
	for idx := range m.approvals {
		if id := m.approvals[idx].ID; m.answered[id] {
			kept[id] = true
		}
	}
	m.answered = kept
	return m
}

func (m ssmModel) nextApproval() *sessions.Approval {
	for idx := range m.approvals {
		if !m.answered[m.approvals[idx].ID] {
			return &m.approvals[idx]
		}
	}
	return nil
}

func (m ssmModel) shownApproval() *sessions.Approval {
	for idx := range m.approvals {
		if m.approvals[idx].ID == m.approvalID {
			return &m.approvals[idx]
		}
	}
	return nil
}

// approvalButtons are the answers the dialog offers, left to right: a write may also be allowed for
// its session.
func (m ssmModel) approvalButtons() []sessions.Answer {
	if a := m.shownApproval(); a != nil && a.Kind == sessions.ApprovalWrite {
		return []sessions.Answer{sessions.Allow, sessions.AllowSession, sessions.Deny}
	}
	return []sessions.Answer{sessions.Allow, sessions.Deny}
}

// handleApprovalKey answers in the approval dialog; Deny has the focus first.
func (m ssmModel) handleApprovalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	buttons := m.approvalButtons()
	switch msg.String() {
	case "left", "right", "tab", "shift+tab":
		step := 1
		if k := msg.String(); k == "left" || k == "shift+tab" {
			step = len(buttons) - 1
		}
		at := slices.Index(buttons, m.approvalChoice)
		m.approvalChoice = buttons[(at+step)%len(buttons)]
		return m, nil
	case "y":
		return m.answerApproval(sessions.Allow)
	case "s":
		if slices.Contains(buttons, sessions.AllowSession) {
			return m.answerApproval(sessions.AllowSession)
		}
		return m, nil
	case "n", "esc":
		return m.answerApproval(sessions.Deny)
	case "enter":
		return m.answerApproval(m.approvalChoice)
	case "ctrl+c":
		answered, answer := m.answer(sessions.Deny)
		next, cmd := answered.handleSessionKey(msg)
		return next, tea.Batch(answer, cmd)
	default:
		return m, nil
	}
}

// answerApproval sends the answer; an approved opening signs in on this view's terminal.
func (m ssmModel) answerApproval(answer sessions.Answer) (tea.Model, tea.Cmd) {
	return m.answer(answer)
}

func (m ssmModel) answer(answer sessions.Answer) (ssmModel, tea.Cmd) {
	allow := answer != sessions.Deny
	write := false
	if a := m.shownApproval(); a != nil {
		write = a.Kind == sessions.ApprovalWrite
	}
	id := m.approvalID
	m.answered = maps.Clone(m.answered)
	if m.answered == nil {
		m.answered = map[sessions.ApprovalID]bool{}
	}
	m.answered[id] = true
	m.mode = ssmModeSessions
	m.notice = i18n.T("ui.ssm_approval.denied_agent_is_told")
	interactive := m.interactive
	switch {
	case allow && write:
		m.notice = i18n.T("ui.ssm_approval.allowed_write_runs")
	case allow:
		m.notice = i18n.T("ui.ssm_approval.allowed_agent_connection_opens")
	default:
		interactive = nil
	}
	m.refreshViewport()
	service := m.service
	cmd := m.act(i18n.T("ui.ssm_approval.answering_agent"), func(ctx context.Context) error {
		err := service.ResolveApproval(ctx, id, answer, interactive)
		if errors.Is(err, sessions.ErrApprovalResolved) {
			// Another view answered first, or the request is gone: nothing to report.
			return nil
		}
		return err
	})
	return m.settleApprovals(), cmd
}

// printable is text an agent sent, fit for the terminal: control characters (escape sequences
// included) are dropped and line breaks become spaces. The gateway cleans it already.
func printable(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		default:
			return r
		}
	}, s)), " ")
}

// renderApprovalDialog draws the pending approval: who asks, for what, why, and the time left.
func (m ssmModel) renderApprovalDialog(width int) string {
	shown := m.shownApproval()
	if shown == nil {
		return ""
	}
	if shown.Kind == sessions.ApprovalWrite {
		return m.renderWriteApproval(shown, width)
	}
	a := *shown
	a.Agent, a.Target, a.Profile, a.Region, a.Reason = printable(a.Agent), printable(a.Target), printable(a.Profile), printable(a.Region), printable(a.Reason)
	dialogWidth := min(width-4, 76)
	inner := max(dialogWidth-8, 20)
	target := m.badge(a.Type) + " " + m.styles.Text.Bold(true).Render(a.Target)
	if badge := m.styles.EnvBadge(sessions.ApprovalEnvironmentOf(m.environments, &a)); badge != "" {
		target += " " + badge
	}
	if a.Writes {
		target += " " + m.styles.WritesBadge()
	}
	rows := []string{m.styles.Text.Bold(true).Render(truncate(i18n.Format("ui.approval.asks", a.Agent), inner)), "", truncate(target, inner)}
	var where []string
	if a.Profile != "" {
		where = append(where, i18n.Format("ui.approval.profile", a.Profile))
	}
	if a.Region != "" {
		where = append(where, i18n.Format("ui.approval.region", a.Region))
	}
	if len(where) > 0 {
		rows = append(rows, m.styles.Muted.Render(truncate(strings.Join(where, " · "), inner)))
	}
	if a.Writes {
		rows = append(rows, m.styles.Danger.Render(truncate(i18n.T("ui.ssm_approval.it_asks_for_writes"), inner)))
	}
	if a.Reason != "" {
		lines := strings.Split(lipgloss.NewStyle().Width(inner).Render("“"+a.Reason+"”"), "\n")
		if len(lines) > maxReasonLines {
			lines = lines[:maxReasonLines]
			lines[maxReasonLines-1] = truncate(strings.TrimRight(lines[maxReasonLines-1], " "), inner-1) + "…"
		}
		rows = append(rows, "", m.styles.Muted.Render(strings.Join(lines, "\n")))
	}
	left := max(int(time.Until(a.ExpiresAt).Round(time.Second).Seconds()), 0)
	rows = append(rows, "", m.styles.Faint.Render(i18n.Format("ui.ssm_approval.expires_in_ds_allow", left)), "", m.approvalButtonRow())
	return m.styles.ModalPanel.Width(dialogWidth).Render(strings.Join(rows, "\n"))
}

// approvalButtonRow draws the answers of the dialog, the focused one highlighted.
func (m ssmModel) approvalButtonRow() string {
	labels := map[sessions.Answer]string{
		sessions.Allow:        i18n.T("ui.ssm_approval.allow"),
		sessions.AllowSession: i18n.T("ui.ssm_approval.allow_session"),
		sessions.Deny:         i18n.T("ui.ssm_approval.deny"),
	}
	buttons := m.approvalButtons()
	if len(buttons) == 3 {
		labels[sessions.Allow] = i18n.T("ui.ssm_approval.allow_once")
	}
	parts := make([]string, 0, len(buttons))
	for _, answer := range buttons {
		style := m.styles.Button
		if answer == m.approvalChoice {
			style = m.styles.ButtonFocus
		}
		parts = append(parts, style.Render(labels[answer]))
	}
	return strings.Join(parts, "  ")
}

// maxDetailLines caps what a write runs in the approval dialog.
const maxDetailLines = 8

// renderWriteApproval draws a write an agent asks to run: who, in which session and target, what
// it runs (its SQL), why, and the time left.
func (m ssmModel) renderWriteApproval(shown *sessions.Approval, width int) string {
	a := *shown
	a.Agent, a.Target, a.Reason, a.Tool = printable(a.Agent), printable(a.Target), printable(a.Reason), printable(a.Tool)
	dialogWidth := min(width-4, 92)
	inner := max(dialogWidth-8, 20)
	target := m.badge(a.Type) + " " + m.styles.Text.Bold(true).Render(a.Target)
	if badge := m.styles.EnvBadge(sessions.ApprovalEnvironmentOf(m.environments, &a)); badge != "" {
		target += " " + badge
	}
	rows := []string{
		m.styles.Text.Bold(true).Render(truncate(i18n.Format("ui.approval.asks_write", a.Agent), inner)), "",
		truncate(target, inner),
		m.styles.Muted.Render(truncate(i18n.Format("ui.approval.write_in", a.Tool, int(a.Session)), inner)),
	}
	if detail := strings.TrimSpace(a.Detail); detail != "" {
		lines := wrapText(detail, inner-2)
		if len(lines) > maxDetailLines {
			lines = append(lines[:maxDetailLines-1], "…")
		}
		for idx, line := range lines {
			lines[idx] = "  " + printable(line)
		}
		rows = append(rows, "", m.styles.Warning.Render(strings.Join(lines, "\n")))
	}
	if a.Reason != "" {
		lines := strings.Split(lipgloss.NewStyle().Width(inner).Render("“"+a.Reason+"”"), "\n")
		if len(lines) > maxReasonLines {
			lines = lines[:maxReasonLines]
			lines[maxReasonLines-1] = truncate(strings.TrimRight(lines[maxReasonLines-1], " "), inner-1) + "…"
		}
		rows = append(rows, "", m.styles.Muted.Render(strings.Join(lines, "\n")))
	}
	left := max(int(time.Until(a.ExpiresAt).Round(time.Second).Seconds()), 0)
	rows = append(rows, "", m.styles.Faint.Render(i18n.Format("ui.ssm_approval.write_expires_in", left)), "", m.approvalButtonRow())
	return m.styles.ModalPanel.Width(dialogWidth).Render(strings.Join(rows, "\n"))
}
