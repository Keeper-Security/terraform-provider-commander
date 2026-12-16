// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// KeeperAI settings are written and read with `pam connection ai`:
//
//	pam connection ai '<uid>' --configuration='<cfg>' [--enabled on|off|default]
//	    [--unset='<level>' ...] [--set='<level>.<terminate|allow|deny>=<value>' ...]
//	pam connection ai '<uid>' --configuration='<cfg>' --remove
//	pam connection ai '<uid>' --configuration='<cfg>' --show   (plain text)
//
// enabled lives in the resource's allowedSettings; the risk
// levels live in a separate ai_settings DAG entry. Unlike `pam connection jit`,
// this command refreshes the main DAG entry after saving, so `get --include-dag`
// stays readable.
//
// The provider replaces the risk levels in one call: --unset every level, then
// --set the planned values (Commander applies all unsets before sets).
//
// Commander bug (18.1.11): when the unsets leave no risk levels,
// apply_ai_setting_changes has already mutated `existing` through a shallow
// copy, so is_default_keeper_ai_settings(existing) is true and the command
// returns without removing anything. The provider uses --remove instead whenever
// the plan has no effective risk levels.

// aiRiskLevels lists the KeeperAI risk levels in the order Commander prints them.
var aiRiskLevels = []string{"critical", "high", "medium", "low"}

const (
	aiShowNotLinked    = "No KeeperAI settings configured"
	aiShowNoRiskLevels = "No risk-level KeeperAI settings configured."

	aiLabelThreatDetection  = "AI Threat Detection"
	aiLabelTerminateSession = "Terminate Session"
	aiLabelAllow            = "Allow"
	aiLabelDeny             = "Deny"
)

// aiLevel is a risk level in a form common to the low and other levels.
// It uses Commander's names: terminate is the level's terminate_session,
// allow/deny are policy_on_detection's monitor/terminate_session tags.
// hasPolicy records whether the configuration has a policy_on_detection block,
// so a read keeps that block's shape.
type aiLevel struct {
	terminate types.Bool
	allow     types.Set
	deny      types.Set
	hasPolicy bool
}

func (m *CommonPamSettingsAiResourceModel) levels() map[string]*aiLevel {
	out := map[string]*aiLevel{}
	if m == nil {
		return out
	}
	for name, l := range map[string]*PamSettingsAiRiskLevelModel{"critical": m.Critical, "high": m.High, "medium": m.Medium} {
		if l == nil {
			continue
		}
		level := &aiLevel{terminate: l.TerminateSession, allow: types.SetNull(types.StringType), deny: types.SetNull(types.StringType)}
		if p := l.PolicyOnDetection; p != nil {
			level.allow, level.deny, level.hasPolicy = p.Monitor, p.TerminateSession, true
		}
		out[name] = level
	}
	if m.Low != nil {
		level := &aiLevel{terminate: types.BoolNull(), allow: types.SetNull(types.StringType), deny: types.SetNull(types.StringType)}
		if p := m.Low.PolicyOnDetection; p != nil {
			level.allow, level.hasPolicy = p.Monitor, true
		}
		out["low"] = level
	}
	return out
}

func setStrings(s types.Set) []string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	var out []string
	for _, e := range s.Elements() {
		if v, ok := e.(types.String); ok && !v.IsNull() && !v.IsUnknown() {
			out = append(out, v.ValueString())
		}
	}
	sort.Strings(out)
	return out
}

func stringSet(values []string) types.Set {
	if len(values) == 0 {
		return types.SetNull(types.StringType)
	}
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

func aiLevelConfigured(l *aiLevel) bool {
	return l != nil && (isSet(l.terminate) || len(setStrings(l.allow)) > 0 || len(setStrings(l.deny)) > 0)
}

// aiLevelEffective reports whether a level differs from Commander's default
// (terminate false, no tags); default levels are not stored.
func aiLevelEffective(name string, l *aiLevel) bool {
	if l == nil {
		return false
	}
	terminate := name != "low" && isSet(l.terminate) && l.terminate.ValueBool()
	return terminate || len(setStrings(l.allow)) > 0 || len(setStrings(l.deny)) > 0
}

func aiTogglesConfigured(m *CommonPamSettingsAiResourceModel) bool {
	return m != nil && isSet(m.Enabled)
}

// aiConfigured reports whether the keeper_ai block is present with at least one value set.
func aiConfigured(m *CommonPamSettingsAiResourceModel) bool {
	if aiTogglesConfigured(m) {
		return true
	}
	for _, l := range m.levels() {
		if aiLevelConfigured(l) {
			return true
		}
	}
	return false
}

func aiHasEffectiveLevels(m *CommonPamSettingsAiResourceModel) bool {
	for name, l := range m.levels() {
		if aiLevelEffective(name, l) {
			return true
		}
	}
	return false
}

func aiTogglesEqual(plan, state *CommonPamSettingsAiResourceModel) bool {
	pe, se := types.BoolNull(), types.BoolNull()
	if plan != nil {
		pe = plan.Enabled
	}
	if state != nil {
		se = state.Enabled
	}
	return pe.Equal(se)
}

func aiLevelsEqual(plan, state *CommonPamSettingsAiResourceModel) bool {
	p, s := plan.levels(), state.levels()
	for _, name := range aiRiskLevels {
		pl, sl := p[name], s[name]
		pc, sc := aiLevelConfigured(pl), aiLevelConfigured(sl)
		if pc != sc {
			return false
		}
		if !pc {
			continue
		}
		if !pl.terminate.Equal(sl.terminate) ||
			strings.Join(setStrings(pl.allow), "\x00") != strings.Join(setStrings(sl.allow), "\x00") ||
			strings.Join(setStrings(pl.deny), "\x00") != strings.Join(setStrings(sl.deny), "\x00") {
			return false
		}
	}
	return true
}

// AiSettingsNeedApply is true when the plan's KeeperAI settings differ from
// state, including first-time apply and removal of a previously set block.
func AiSettingsNeedApply(plan, state *CommonPamSettingsAiResourceModel) bool {
	if !aiConfigured(plan) && !aiConfigured(state) {
		return false
	}
	return !aiTogglesEqual(plan, state) || !aiLevelsEqual(plan, state)
}

func aiToggleValue(v types.Bool) string {
	if !isSet(v) {
		return utils.ValueDefault
	}
	if v.ValueBool() {
		return utils.ValueOn
	}
	return utils.ValueOff
}

// aiSetSpecs returns the --set values for the plan's effective risk levels.
func aiSetSpecs(m *CommonPamSettingsAiResourceModel) []string {
	var specs []string
	levels := m.levels()
	for _, name := range aiRiskLevels {
		l := levels[name]
		if !aiLevelEffective(name, l) {
			continue
		}
		if name != "low" && isSet(l.terminate) && l.terminate.ValueBool() {
			specs = append(specs, name+".terminate=true")
		}
		for _, tag := range setStrings(l.allow) {
			specs = append(specs, name+".allow="+tag)
		}
		for _, tag := range setStrings(l.deny) {
			specs = append(specs, name+".deny="+tag)
		}
	}
	return specs
}

// pamAiBaseCommand builds `pam connection ai '<uid>' [--configuration=...]`.
// An empty configuration is omitted: Commander then uses the record's only
// PAM configuration link.
func pamAiBaseCommand(recordUID, configuration string) []string {
	parts := []string{utils.CmdPamConnectionAi, fmt.Sprintf("'%s'", recordUID)}
	if configuration != "" {
		parts = append(parts, utils.FlagArg(utils.FlagConfiguration, configuration))
	}
	return parts
}

// pamAiCommands returns the `pam connection ai` commands that move the stored
// KeeperAI settings from state to plan.
func pamAiCommands(recordUID, configuration string, plan, state *CommonPamSettingsAiResourceModel) []string {
	var commands []string
	levelsChanged := !aiLevelsEqual(plan, state)
	togglesChanged := !aiTogglesEqual(plan, state)
	specs := aiSetSpecs(plan)

	// No effective levels left: --remove (unsetting every level is a no-op in
	// Commander, see the bug note above). --remove cannot be combined.
	if levelsChanged && len(specs) == 0 && aiHasEffectiveLevels(state) {
		commands = append(commands, strings.Join(append(pamAiBaseCommand(recordUID, configuration), utils.FlagAiRemove), " "))
	}

	parts := pamAiBaseCommand(recordUID, configuration)
	base := len(parts)
	if togglesChanged {
		enabled := types.BoolNull()
		if plan != nil {
			enabled = plan.Enabled
		}
		parts = append(parts, fmt.Sprintf("%s %s", utils.FlagAiEnabled, aiToggleValue(enabled)))
	}
	if levelsChanged && len(specs) > 0 {
		for _, level := range aiRiskLevels {
			parts = append(parts, utils.FlagArg(utils.FlagAiUnset, level))
		}
		for _, spec := range specs {
			parts = append(parts, utils.FlagArg(utils.FlagAiSet, spec))
		}
	}
	if len(parts) > base {
		commands = append(commands, strings.Join(parts, " "))
	}
	return commands
}

// ApplyAiSettings writes (or removes) the KeeperAI settings of a record, for
// resources that do not use ApplyPamSettings (PAM Cloud). The record must
// already be linked to configuration.
func ApplyAiSettings(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string, plan, state *CommonPamSettingsAiResourceModel) error {
	return applyPamAiSettings(ctx, apiManager, recordUID, configuration, plan, state)
}

// AiConfigured reports whether the keeper_ai block is present with a value set.
func AiConfigured(m *CommonPamSettingsAiResourceModel) bool { return aiConfigured(m) }

// applyPamAiSettings writes (or removes) the KeeperAI settings of a record.
func applyPamAiSettings(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string, plan, state *CommonPamSettingsAiResourceModel) error {
	for _, command := range pamAiCommands(recordUID, configuration, plan, state) {
		if _, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamAiSettingsFailed); err != nil {
			return err
		}
	}
	return nil
}

// aiShow is the parsed `pam connection ai --show` output.
type aiShow struct {
	enabled types.Bool
	levels  map[string]*aiShowLevel
}

type aiShowLevel struct {
	terminate   bool
	allow, deny []string
}

func parseAiToggle(value string) types.Bool {
	switch value {
	case utils.ValueOn:
		return types.BoolValue(true)
	case utils.ValueOff:
		return types.BoolValue(false)
	}
	return types.BoolNull()
}

// parseAiShowLines parses `pam connection ai --show` lines. It returns nil
// when the record is not linked to a PAM configuration.
func parseAiShowLines(lines []string) *aiShow {
	result := &aiShow{enabled: types.BoolNull(), levels: map[string]*aiShowLevel{}}
	found := false
	var level *aiShowLevel
	var list *[]string
	for _, raw := range lines {
		line := strings.TrimSpace(ansiEscapePattern.ReplaceAllString(raw, ""))
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, aiShowNotLinked):
			return nil
		case strings.HasPrefix(line, "- ") && list != nil:
			*list = append(*list, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
			continue
		}
		label, value, _ := strings.Cut(line, ":")
		label, value = strings.TrimSpace(label), strings.TrimSpace(value)
		switch {
		case label == aiLabelThreatDetection:
			result.enabled, found = parseAiToggle(value), true
		case value == "" && isAiLevelHeader(label):
			level, list = &aiShowLevel{}, nil
			result.levels[strings.ToLower(label)] = level
			found = true
		case level != nil && label == aiLabelTerminateSession:
			level.terminate, list = value == "True", nil
		case level != nil && label == aiLabelAllow && value == "":
			list = &level.allow
		case level != nil && label == aiLabelDeny && value == "":
			list = &level.deny
		default:
			list = nil
		}
	}
	if !found {
		return nil
	}
	return result
}

func isAiLevelHeader(label string) bool {
	for _, l := range aiRiskLevels {
		if label == strings.ToUpper(l) {
			return true
		}
	}
	return false
}

// aiTerminateFromShow maps a remote terminate value onto the configured shape:
// an unset terminate stays null while Commander reports the default (false).
func aiTerminateFromShow(remote bool, existing types.Bool) types.Bool {
	if !remote && !isSet(existing) {
		return types.BoolNull()
	}
	return types.BoolValue(remote)
}

// aiLevelFromShow maps a parsed level onto a model, keeping the configured
// shape: a level the configuration does not set is only returned when
// Commander stores a non-default value for it, so it shows as drift.
func aiLevelFromShow(remote *aiShowLevel, existing *aiLevel) *aiLevel {
	if remote == nil {
		remote = &aiShowLevel{}
	}
	if !aiLevelConfigured(existing) {
		if !remote.terminate && len(remote.allow) == 0 && len(remote.deny) == 0 {
			return nil
		}
		// Not configured (or a data source): report the stored value as is.
		existing = &aiLevel{terminate: types.BoolValue(remote.terminate)}
	}
	return &aiLevel{
		terminate: aiTerminateFromShow(remote.terminate, existing.terminate),
		allow:     stringSet(remote.allow),
		deny:      stringSet(remote.deny),
		hasPolicy: existing.hasPolicy || len(remote.allow) > 0 || len(remote.deny) > 0,
	}
}

// riskLevelModel builds the critical/high/medium model from a level.
func (l *aiLevel) riskLevelModel() *PamSettingsAiRiskLevelModel {
	m := &PamSettingsAiRiskLevelModel{TerminateSession: l.terminate}
	if l.hasPolicy {
		m.PolicyOnDetection = &PamSettingsAiPolicyModel{Monitor: l.allow, TerminateSession: l.deny}
	}
	return m
}

// lowRiskLevelModel builds the low model from a level.
func (l *aiLevel) lowRiskLevelModel() *PamSettingsAiLowRiskLevelModel {
	m := &PamSettingsAiLowRiskLevelModel{}
	if l.hasPolicy {
		m.PolicyOnDetection = &PamSettingsAiLowPolicyModel{Monitor: l.allow}
	}
	return m
}

// aiModelFromShow maps parsed `--show` output onto the keeper_ai block, using
// existing (state, or nil for data sources) to keep the configured shape.
func aiModelFromShow(remote *aiShow, existing *CommonPamSettingsAiResourceModel) *CommonPamSettingsAiResourceModel {
	if remote == nil {
		remote = &aiShow{enabled: types.BoolNull()}
	}
	existingLevels := existing.levels()
	out := &CommonPamSettingsAiResourceModel{Enabled: remote.enabled}
	for _, name := range aiRiskLevels {
		l := aiLevelFromShow(remote.levels[name], existingLevels[name])
		if l == nil {
			continue
		}
		switch name {
		case "low":
			out.Low = l.lowRiskLevelModel()
		case "critical":
			out.Critical = l.riskLevelModel()
		case "high":
			out.High = l.riskLevelModel()
		case "medium":
			out.Medium = l.riskLevelModel()
		}
	}
	return out
}

// ParseAiShowOutput parses `pam connection ai --show` output into the ai
// block a data source reports. It returns nil when nothing is configured.
func ParseAiShowOutput(output string) *CommonPamSettingsAiResourceModel {
	remote := parseAiShowLines(jitShowLines(output))
	if remote == nil {
		return nil
	}
	m := aiModelFromShow(remote, nil)
	if !aiConfigured(m) {
		return nil
	}
	return m
}

func readAiShow(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string) (*aiShow, error) {
	command := strings.Join(append(pamAiBaseCommand(recordUID, configuration), utils.FlagAiShow), " ")
	resp, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryReadPamAiSettingsFailed)
	if err != nil || resp == nil {
		return nil, err
	}
	lines := append(jitShowLines(resp.Message.String()), dataLines(resp.Data)...)
	return parseAiShowLines(lines), nil
}

// ReadAiSettings runs `pam connection ai --show` for a data source. It returns
// (nil, nil) when the record has no KeeperAI settings.
func ReadAiSettings(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string) (*CommonPamSettingsAiResourceModel, error) {
	remote, err := readAiShow(ctx, apiManager, recordUID, configuration)
	if err != nil || remote == nil {
		return nil, err
	}
	m := aiModelFromShow(remote, nil)
	if !aiConfigured(m) {
		return nil, nil
	}
	return m, nil
}

// RefreshAiSettings re-reads the KeeperAI settings of a resource whose state
// has a keeper_ai block. It skips the extra command when state has none. On error it
// returns existing unchanged together with the error.
func RefreshAiSettings(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration types.String, existing *CommonPamSettingsAiResourceModel) (*CommonPamSettingsAiResourceModel, error) {
	if !aiConfigured(existing) || !isSet(configuration) || configuration.ValueString() == "" {
		return existing, nil
	}
	remote, err := readAiShow(ctx, apiManager, recordUID, configuration.ValueString())
	if err != nil {
		return existing, err
	}
	return aiModelFromShow(remote, existing), nil
}
