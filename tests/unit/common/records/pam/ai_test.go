// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords_test

import (
	"context"
	"strings"
	"testing"

	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func tags(values ...string) types.Set {
	if len(values) == 0 {
		return types.SetNull(types.StringType)
	}
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

// level builds a risk level. monitor/terminate are policy_on_detection tags;
// the policy block is omitted when both are empty, as a user would write it.
func level(terminateSession types.Bool, monitor, terminate types.Set) *commonpamrecords.PamSettingsAiRiskLevelModel {
	l := &commonpamrecords.PamSettingsAiRiskLevelModel{TerminateSession: terminateSession}
	if !monitor.IsNull() || !terminate.IsNull() {
		l.PolicyOnDetection = &commonpamrecords.PamSettingsAiPolicyModel{Monitor: monitor, TerminateSession: terminate}
	}
	return l
}

func lowLevel(monitor types.Set) *commonpamrecords.PamSettingsAiLowRiskLevelModel {
	return &commonpamrecords.PamSettingsAiLowRiskLevelModel{
		PolicyOnDetection: &commonpamrecords.PamSettingsAiLowPolicyModel{Monitor: monitor},
	}
}

// fullAi mirrors the settings applied live on the scratch machine.
func fullAi() *commonpamrecords.CommonPamSettingsAiResourceModel {
	return &commonpamrecords.CommonPamSettingsAiResourceModel{
		Enabled:          types.BoolValue(true),
		SessionTerminate: types.BoolValue(false),
		Critical:         level(types.BoolValue(true), tags("chmod"), tags("kill -9")),
		High:             level(types.BoolNull(), tags("sudo su"), tags()),
		Low:              lowLevel(tags("ls")),
	}
}

// liveShowCLI is the `pam connection ai --show` output captured from Commander
// 18.1.11 after applying fullAi().
const liveShowCLI = `KeeperAI Settings for JIT Test Machine (ptubzLtRoMdCk5hEMChKXg):
  AI Threat Detection: on
  AI Session Terminate on Detection: off

  Version: v1.0.0

  CRITICAL:
    Terminate Session: True
    Allow:
      - chmod
    Deny:
      - kill -9

  HIGH:
    Terminate Session: False
    Allow:
      - sudo su

  LOW:
    Terminate Session: False
    Allow:
      - ls
`

// Service Mode returns the same output as a JSON array of trimmed lines.
const liveShowServiceMode = `["KeeperAI Settings for JIT Test Machine (ptubzLtRoMdCk5hEMChKXg):","AI Threat Detection: on",` +
	`"AI Session Terminate on Detection: off","Version: v1.0.0","CRITICAL:","Terminate Session: True","Allow:","- chmod",` +
	`"Deny:","- kill -9","HIGH:","Terminate Session: False","Allow:","- sudo su","LOW:","Terminate Session: False","Allow:","- ls"]`

func assertEqual(t *testing.T, name string, got, want attr.Value) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

func TestParseAiShowOutput(t *testing.T) {
	for name, output := range map[string]string{"cli": liveShowCLI, "service mode": liveShowServiceMode} {
		got := commonpamrecords.ParseAiShowOutput(output)
		if got == nil {
			t.Fatalf("%s: expected settings, got nil", name)
		}
		assertEqual(t, name+" enabled", got.Enabled, types.BoolValue(true))
		assertEqual(t, name+" session_terminate", got.SessionTerminate, types.BoolValue(false))
		if got.Critical == nil || got.High == nil || got.Low == nil || got.Medium != nil {
			t.Fatalf("%s: unexpected levels %+v", name, got)
		}
		if got.Critical.PolicyOnDetection == nil || got.High.PolicyOnDetection == nil || got.Low.PolicyOnDetection == nil {
			t.Fatalf("%s: expected policy_on_detection on every level with tags, got %+v", name, got)
		}
		assertEqual(t, name+" critical.terminate_session", got.Critical.TerminateSession, types.BoolValue(true))
		assertEqual(t, name+" critical.policy.monitor", got.Critical.PolicyOnDetection.Monitor, tags("chmod"))
		assertEqual(t, name+" critical.policy.terminate_session (tag with a space)", got.Critical.PolicyOnDetection.TerminateSession, tags("kill -9"))
		assertEqual(t, name+" high.terminate_session (data source: printed false)", got.High.TerminateSession, types.BoolValue(false))
		assertEqual(t, name+" high.policy.monitor", got.High.PolicyOnDetection.Monitor, tags("sudo su"))
		assertEqual(t, name+" high.policy.terminate_session", got.High.PolicyOnDetection.TerminateSession, types.SetNull(types.StringType))
		assertEqual(t, name+" low.policy.monitor", got.Low.PolicyOnDetection.Monitor, tags("ls"))
	}
}

func TestParseAiShowOutput_Empty(t *testing.T) {
	cases := map[string]string{
		"defaults only": `["KeeperAI Settings for X (uid):","AI Threat Detection: default","AI Session Terminate on Detection: default","No risk-level KeeperAI settings configured."]`,
		"not linked":    `["KeeperAI Settings for X (uid):","No KeeperAI settings configured (record is not linked to a PAM Configuration)."]`,
		"no output":     "",
	}
	for name, output := range cases {
		if got := commonpamrecords.ParseAiShowOutput(output); got != nil {
			t.Errorf("%s: expected nil, got %+v", name, got)
		}
	}
	got := commonpamrecords.ParseAiShowOutput(`["KeeperAI Settings for X (uid):","AI Threat Detection: on","AI Session Terminate on Detection: default","No risk-level KeeperAI settings configured."]`)
	if got == nil || !got.Enabled.Equal(types.BoolValue(true)) || !got.SessionTerminate.IsNull() || got.Critical != nil {
		t.Errorf("toggles only: got %+v", got)
	}
}

func aiCommands(t *testing.T, plan, state *commonpamrecords.CommonPamSettingsAiResourceModel) []string {
	t.Helper()
	am, commands, closeFn := newJitApiManager(t, nil)
	defer closeFn()
	var statePam *commonpamrecords.CommonPamSettingsFieldResourceModel
	if state != nil {
		statePam = sshPamSettings(nil)
		statePam.Ai = state
	}
	planPam := sshPamSettings(nil)
	planPam.Ai = plan
	if err := commonpamrecords.ApplyPamSettings(context.Background(), am, utils.CmdRecordUpdate, "rec-uid", planPam, statePam); err != nil {
		t.Fatalf("ApplyPamSettings failed: %v", err)
	}
	var got []string
	for _, c := range *commands {
		if strings.HasPrefix(c, utils.CmdPamConnectionAi) {
			got = append(got, c)
		}
	}
	return got
}

const aiBase = `pam connection ai 'rec-uid' --configuration='config-uid'`
const aiUnsetAll = ` --unset='critical' --unset='high' --unset='medium' --unset='low'`

func TestPamAiCommands(t *testing.T) {
	cases := []struct {
		name        string
		plan, state *commonpamrecords.CommonPamSettingsAiResourceModel
		want        []string
	}{
		{
			name: "create: toggles and every level in one call",
			plan: fullAi(),
			want: []string{aiBase + ` --enabled on --session-terminate off` + aiUnsetAll +
				` --set='critical.terminate=true' --set='critical.allow=chmod' --set='critical.deny=kill -9'` +
				` --set='high.allow=sudo su' --set='low.allow=ls'`},
		},
		{name: "unchanged: no command", plan: fullAi(), state: fullAi(), want: nil},
		{
			name: "toggle only",
			plan: func() *commonpamrecords.CommonPamSettingsAiResourceModel {
				a := fullAi()
				a.Enabled = types.BoolValue(false)
				return a
			}(),
			state: fullAi(),
			want:  []string{aiBase + ` --enabled off --session-terminate off`},
		},
		{
			name: "toggle removed: default",
			plan: func() *commonpamrecords.CommonPamSettingsAiResourceModel {
				a := fullAi()
				a.SessionTerminate = types.BoolNull()
				return a
			}(),
			state: fullAi(),
			want:  []string{aiBase + ` --enabled on --session-terminate default`},
		},
		{
			name:  "levels only: unset all then set",
			plan:  func() *commonpamrecords.CommonPamSettingsAiResourceModel { a := fullAi(); a.High = nil; return a }(),
			state: fullAi(),
			want: []string{aiBase + aiUnsetAll +
				` --set='critical.terminate=true' --set='critical.allow=chmod' --set='critical.deny=kill -9' --set='low.allow=ls'`},
		},
		{
			name:  "all levels removed: --remove (unset-all is a no-op in Commander)",
			plan:  &commonpamrecords.CommonPamSettingsAiResourceModel{Enabled: types.BoolValue(true), SessionTerminate: types.BoolValue(false)},
			state: fullAi(),
			want:  []string{aiBase + ` --remove`},
		},
		{
			name:  "only default-valued levels left: --remove",
			plan:  &commonpamrecords.CommonPamSettingsAiResourceModel{Enabled: types.BoolValue(true), SessionTerminate: types.BoolValue(false), Critical: level(types.BoolValue(false), tags(), tags())},
			state: fullAi(),
			want:  []string{aiBase + ` --remove`},
		},
		{
			name:  "block removed: --remove, then toggles to default",
			plan:  nil,
			state: fullAi(),
			want:  []string{aiBase + ` --remove`, aiBase + ` --enabled default --session-terminate default`},
		},
	}
	for _, c := range cases {
		got := aiCommands(t, c.plan, c.state)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

// KeeperAI is applied after the connection edit and before the pamSettings
// field update.
func TestApplyPamSettings_AiOrder(t *testing.T) {
	am, commands, closeFn := newJitApiManager(t, nil)
	defer closeFn()
	plan := sshPamSettings(nil)
	plan.Ai = fullAi()
	if err := commonpamrecords.ApplyPamSettings(context.Background(), am, utils.CmdRecordUpdate, "rec-uid", plan, nil); err != nil {
		t.Fatalf("ApplyPamSettings failed: %v", err)
	}
	ai, conn, field := -1, -1, -1
	for i, c := range *commands {
		switch {
		case strings.HasPrefix(c, utils.CmdPamConnectionAi):
			ai = i
		case strings.HasPrefix(c, utils.CmdPamConnectionEdit) && strings.Contains(c, utils.FlagConnections):
			conn = i
		case strings.Contains(c, utils.FlagPamSettings+"=$JSON:"):
			field = i
		}
	}
	if conn < 0 || conn >= ai || ai >= field {
		t.Errorf("expected connection edit < ai < pamSettings field update, got %v", *commands)
	}
}

func TestRefreshAiSettings_KeepsConfiguredShape(t *testing.T) {
	// Configured: critical.terminate=false only (a default value Commander does
	// not store), high with tags. Remote has only HIGH.
	existing := &commonpamrecords.CommonPamSettingsAiResourceModel{
		Enabled:  types.BoolValue(true),
		Critical: level(types.BoolValue(false), tags(), tags()),
		High:     level(types.BoolNull(), tags("sudo su"), tags()),
	}
	remote := []string{"KeeperAI Settings for X (uid):", "AI Threat Detection: on", "AI Session Terminate on Detection: default",
		"Version: v1.0.0", "HIGH:", "Terminate Session: False", "Allow:", "- sudo su", "MEDIUM:", "Terminate Session: True"}
	am, commands, closeFn := newJitApiManager(t, func(string) interface{} { return remote })
	defer closeFn()

	got, err := commonpamrecords.RefreshAiSettings(context.Background(), am, "rec-uid", types.StringValue("config-uid"), existing)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if idx := indexOfCommand(*commands, utils.CmdPamConnectionAi); idx < 0 || (*commands)[idx] != aiBase+` --show` {
		t.Errorf("expected a --show command, got %v", *commands)
	}
	assertEqual(t, "enabled", got.Enabled, types.BoolValue(true))
	assertEqual(t, "session_terminate (default -> null)", got.SessionTerminate, types.BoolNull())
	if got.Critical == nil {
		t.Fatal("critical: configured terminate=false must not disappear")
	}
	assertEqual(t, "critical.terminate_session stays false", got.Critical.TerminateSession, types.BoolValue(false))
	if got.Critical.PolicyOnDetection != nil {
		t.Errorf("critical: no policy_on_detection configured or stored, so none should be read back, got %+v", got.Critical.PolicyOnDetection)
	}
	assertEqual(t, "high.terminate_session stays null", got.High.TerminateSession, types.BoolNull())
	if got.High.PolicyOnDetection == nil {
		t.Fatal("high: policy_on_detection should be read back")
	}
	assertEqual(t, "high.policy.monitor", got.High.PolicyOnDetection.Monitor, tags("sudo su"))
	if got.Medium == nil || !got.Medium.TerminateSession.Equal(types.BoolValue(true)) {
		t.Errorf("medium: a level set outside Terraform must show as drift, got %+v", got.Medium)
	}
}

func TestRefreshAiSettings_NoAiInStateRunsNoCommand(t *testing.T) {
	am, commands, closeFn := newJitApiManager(t, nil)
	defer closeFn()
	got, err := commonpamrecords.RefreshAiSettings(context.Background(), am, "rec-uid", types.StringValue("config-uid"), nil)
	if err != nil || got != nil {
		t.Errorf("expected (nil, nil), got (%v, %v)", got, err)
	}
	if indexOfCommand(*commands, utils.CmdPamConnectionAi) >= 0 {
		t.Errorf("did not expect a command, got %v", *commands)
	}
}

// A configured policy_on_detection block must survive a read even when the
// vault no longer has its tags, so the plan shows a tag diff, not a block diff.
func TestRefreshAiSettings_KeepsPolicyBlockWhenTagsRemoved(t *testing.T) {
	existing := &commonpamrecords.CommonPamSettingsAiResourceModel{
		Critical: level(types.BoolValue(true), tags("chmod"), tags()),
	}
	remote := []string{"KeeperAI Settings for X (uid):", "AI Threat Detection: default", "AI Session Terminate on Detection: default",
		"Version: v1.0.0", "CRITICAL:", "Terminate Session: True"}
	am, _, closeFn := newJitApiManager(t, func(string) interface{} { return remote })
	defer closeFn()

	got, err := commonpamrecords.RefreshAiSettings(context.Background(), am, "rec-uid", types.StringValue("config-uid"), existing)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Critical == nil || got.Critical.PolicyOnDetection == nil {
		t.Fatalf("critical.policy_on_detection should be kept, got %+v", got.Critical)
	}
	assertEqual(t, "critical.policy.monitor (removed in vault)", got.Critical.PolicyOnDetection.Monitor, types.SetNull(types.StringType))
}
