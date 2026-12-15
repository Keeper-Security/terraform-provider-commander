// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// JIT (Just-In-Time) settings live in a separate, encrypted jit_settings DAG
// entry on the resource vertex. They are not part of the pamSettings record
// field nor of allowedSettings, so `get --include-dag` never returns them.
// They are written and read only with `pam connection jit`:
//
//	pam connection jit '<uid>' --configuration='<cfg>' [--create-ephemeral true|false]
//	    [--elevate true|false] [--elevation-method=group|role] [--elevation-string=...]
//	    [--base-distinguished-name=...] [--ephemeral-account-type=linux|mac|windows|domain]
//	    [--pam-directory-record=<pamDirectory UID>]
//	pam connection jit '<uid>' --configuration='<cfg>' --remove
//	pam connection jit '<uid>' --configuration='<cfg>' --show   (plain text)
//
// Commander bug (18.1.11): unlike `pam connection ai`, `pam connection jit`
// does not call refresh_meta_to_latest() after saving. The jit_settings entry
// becomes the newest DAG data entry, which `get --include-dag` then fails to
// decode (dagDebug.content_error) and pamSettingsEnabled comes back all null.
// ApplyPamSettings therefore writes JIT before the tunnel/connection edits, and
// ExtractPamSettingsFromResponse falls back to prior state for the affected
// values (see fallbackDagState).

// jitShowNoSettings is printed by `pam connection jit --show` when nothing is configured.
const jitShowNoSettings = "No JIT settings configured."

// Labels printed by `pam connection jit --show`, one "Label: value" per line.
// Commander prints Python bools ("True"/"False").
const (
	jitLabelCreateEphemeral       = "Create Ephemeral"
	jitLabelElevate               = "Elevate"
	jitLabelElevationMethod       = "Elevation Method"
	jitLabelElevationString       = "Elevation String"
	jitLabelElevationExpiry       = "Elevation Expiry"
	jitLabelBaseDistinguishedName = "Base Distinguished Name"
	jitLabelEphemeralAccountType  = "Ephemeral Account Type"
	jitLabelPamDirectory          = "PAM Directory"
)

var ansiEscapePattern = regexp.MustCompile(`\x1B(?:[@-Z\\-_]|\[[0-?]*[ -/]*[@-~])`)

func nullJit() *CommonPamSettingsJitResourceModel {
	return &CommonPamSettingsJitResourceModel{
		CreateEphemeral:       types.BoolNull(),
		Elevate:               types.BoolNull(),
		ElevationMethod:       types.StringNull(),
		ElevationString:       types.StringNull(),
		ElevationExpiry:       types.StringNull(),
		BaseDistinguishedName: types.StringNull(),
		EphemeralAccountType:  types.StringNull(),
		PamDirectoryRecord:    types.StringNull(),
	}
}

func isSet(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// jitValues lists the attributes of a jit block in a fixed order.
func jitValues(j *CommonPamSettingsJitResourceModel) []attr.Value {
	return []attr.Value{
		j.CreateEphemeral, j.Elevate, j.ElevationMethod, j.ElevationString, j.ElevationExpiry,
		j.BaseDistinguishedName, j.EphemeralAccountType, j.PamDirectoryRecord,
	}
}

// jitConfigured reports whether the jit block is present with at least one
// value set. With SingleNestedBlock, an absent block can surface as nil or as
// a struct whose attributes are all null.
func jitConfigured(j *CommonPamSettingsJitResourceModel) bool {
	if j == nil {
		return false
	}
	for _, v := range jitValues(j) {
		if isSet(v) {
			return true
		}
	}
	return false
}

// JitSettingsNeedApply is true when the plan's JIT settings differ from state,
// including first-time apply and removal of a previously configured block.
func JitSettingsNeedApply(plan, state *CommonPamSettingsJitResourceModel) bool {
	planSet, stateSet := jitConfigured(plan), jitConfigured(state)
	switch {
	case !planSet && !stateSet:
		return false
	case planSet != stateSet:
		return true
	}
	p, s := jitValues(plan), jitValues(state)
	for i := range p {
		if !p[i].Equal(s[i]) {
			return true
		}
	}
	return false
}

// jitFieldCleared reports whether a value set in state is null in plan.
// `pam connection jit` merges into the stored settings and has no flag to clear
// a single value, so a cleared value needs a --remove before the new values.
func jitFieldCleared(plan, state *CommonPamSettingsJitResourceModel) bool {
	if !jitConfigured(state) {
		return false
	}
	p, s := jitValues(plan), jitValues(state)
	for i := range p {
		if isSet(s[i]) && !isSet(p[i]) {
			return true
		}
	}
	return false
}

// configurationLinked reports whether state shows the record already linked to
// configuration. `pam connection jit` fails on records with no PAM
// configuration link, so the caller links first when this is false.
func configurationLinked(statePamSettings *CommonPamSettingsFieldResourceModel, configuration string) bool {
	return statePamSettings != nil &&
		isSet(statePamSettings.Configuration) &&
		statePamSettings.Configuration.ValueString() == configuration
}

// pamJitBaseCommand builds `pam connection jit '<uid>' [--configuration=...]`.
// An empty configuration is omitted: Commander then uses the record's only
// PAM configuration link (and asks for --configuration when there are several).
func pamJitBaseCommand(recordUID, configuration string) []string {
	parts := []string{utils.CmdPamConnectionJit, fmt.Sprintf("'%s'", recordUID)}
	if configuration != "" {
		parts = append(parts, utils.FlagArg(utils.FlagConfiguration, configuration))
	}
	return parts
}

// buildPamJitRemoveCommand builds `pam connection jit ... --remove`.
func buildPamJitRemoveCommand(recordUID, configuration string) string {
	return strings.Join(append(pamJitBaseCommand(recordUID, configuration), utils.FlagJitRemove), " ")
}

// buildPamJitSetCommand builds `pam connection jit` with a flag for every
// value set in jit.
func buildPamJitSetCommand(recordUID, configuration string, j *CommonPamSettingsJitResourceModel) string {
	parts := pamJitBaseCommand(recordUID, configuration)
	appendBool := func(flag string, v types.Bool) {
		if isSet(v) {
			parts = append(parts, fmt.Sprintf("%s %t", flag, v.ValueBool()))
		}
	}
	appendString := func(flag string, v types.String) {
		if isSet(v) {
			parts = append(parts, utils.FlagArg(flag, v.ValueString()))
		}
	}
	appendBool(utils.FlagCreateEphemeral, j.CreateEphemeral)
	appendBool(utils.FlagElevate, j.Elevate)
	appendString(utils.FlagElevationMethod, j.ElevationMethod)
	appendString(utils.FlagElevationString, j.ElevationString)
	appendString(utils.FlagElevationExpiry, j.ElevationExpiry)
	appendString(utils.FlagBaseDistinguishedName, j.BaseDistinguishedName)
	appendString(utils.FlagEphemeralAccountType, j.EphemeralAccountType)
	appendString(utils.FlagPamDirectoryRecord, j.PamDirectoryRecord)
	return strings.Join(parts, " ")
}

// pamJitCommands returns the commands that move the stored JIT settings from
// state to plan: --remove when the block is removed; --remove then set when a
// previously set value is cleared; otherwise a single set.
func pamJitCommands(recordUID, configuration string, plan, state *CommonPamSettingsJitResourceModel) []string {
	if !jitConfigured(plan) {
		return []string{buildPamJitRemoveCommand(recordUID, configuration)}
	}
	var commands []string
	if jitFieldCleared(plan, state) {
		commands = append(commands, buildPamJitRemoveCommand(recordUID, configuration))
	}
	return append(commands, buildPamJitSetCommand(recordUID, configuration, plan))
}

// ApplyJitSettings writes (or removes) the JIT settings of a record, for
// resources that do not use ApplyPamSettings (PAM Cloud). The record must
// already be linked to configuration.
func ApplyJitSettings(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string, plan, state *CommonPamSettingsJitResourceModel) error {
	return applyPamJitSettings(ctx, apiManager, recordUID, configuration, plan, state)
}

// JitConfigured reports whether the jit block is present with a value set.
func JitConfigured(j *CommonPamSettingsJitResourceModel) bool { return jitConfigured(j) }

// applyPamJitSettings writes (or removes) the JIT settings of a record.
func applyPamJitSettings(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string, plan, state *CommonPamSettingsJitResourceModel) error {
	for _, command := range pamJitCommands(recordUID, configuration, plan, state) {
		if _, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamJitSettingsFailed); err != nil {
			return err
		}
	}
	return nil
}

// jitShowLines splits `pam connection jit --show` output into lines. Service
// Mode returns multi-line output as a JSON array of trimmed lines, which
// FlexibleMessage keeps as its JSON text; the CLI prints newline-separated text.
func jitShowLines(output string) []string {
	trimmed := strings.TrimSpace(output)
	var lines []string
	if strings.HasPrefix(trimmed, "[") && json.Unmarshal([]byte(trimmed), &lines) == nil {
		return lines
	}
	return strings.Split(output, "\n")
}

// parsePythonBool parses Commander's printed Python bool.
func parsePythonBool(s string) types.Bool {
	switch s {
	case "True":
		return types.BoolValue(true)
	case "False":
		return types.BoolValue(false)
	}
	return types.BoolNull()
}

// directoryUIDFromShow extracts the UID from "<title> (<uid>)".
func directoryUIDFromShow(s string) types.String {
	open, closeIdx := strings.LastIndex(s, "("), strings.LastIndex(s, ")")
	if open < 0 || closeIdx <= open+1 {
		return types.StringNull()
	}
	return types.StringValue(strings.TrimSpace(s[open+1 : closeIdx]))
}

// parseJitShowLines parses `pam connection jit --show` lines. It returns nil
// when no JIT settings are configured.
func parseJitShowLines(lines []string) *CommonPamSettingsJitResourceModel {
	result, found := nullJit(), false
	for _, raw := range lines {
		line := strings.TrimSpace(ansiEscapePattern.ReplaceAllString(raw, ""))
		if strings.Contains(line, jitShowNoSettings) {
			return nil
		}
		label, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(label) {
		case jitLabelCreateEphemeral:
			result.CreateEphemeral = parsePythonBool(value)
		case jitLabelElevate:
			result.Elevate = parsePythonBool(value)
		case jitLabelElevationMethod:
			result.ElevationMethod = utils.StringOrNull(value)
		case jitLabelElevationString:
			result.ElevationString = utils.StringOrNull(value)
		case jitLabelElevationExpiry:
			result.ElevationExpiry = parsePrintedElevationExpiry(value)
		case jitLabelBaseDistinguishedName:
			result.BaseDistinguishedName = utils.StringOrNull(value)
		case jitLabelEphemeralAccountType:
			result.EphemeralAccountType = utils.StringOrNull(value)
		case jitLabelPamDirectory:
			result.PamDirectoryRecord = directoryUIDFromShow(value)
		default:
			continue
		}
		found = true
	}
	if !found {
		return nil
	}
	return result
}

// ParseJitShowOutput parses `pam connection jit --show` output. It returns nil
// when no JIT settings are configured.
func ParseJitShowOutput(output string) *CommonPamSettingsJitResourceModel {
	return parseJitShowLines(jitShowLines(output))
}

// dataLines returns the printable lines of an API response's data value.
func dataLines(data any) []string {
	switch v := data.(type) {
	case string:
		return jitShowLines(v)
	case []any:
		lines := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				lines = append(lines, s)
			}
		}
		return lines
	}
	return nil
}

// ReadJitSettings runs `pam connection jit --show` and parses its output.
// It returns (nil, nil) when the record has no JIT settings.
func ReadJitSettings(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string) (*CommonPamSettingsJitResourceModel, error) {
	command := strings.Join(append(pamJitBaseCommand(recordUID, configuration), utils.FlagJitShow), " ")
	resp, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryReadPamJitSettingsFailed)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, nil
	}
	// Service Mode returns printed output in message; data is checked as a fallback.
	lines := append(jitShowLines(resp.Message.String()), dataLines(resp.Data)...)
	return parseJitShowLines(lines), nil
}

// jitNotLinked is part of Commander's error for a record with no PAM configuration link.
const jitNotLinked = "not set up for connections"

// IsNotLinkedError reports whether err says the record has no PAM
// configuration link, so there are no JIT settings to read.
func IsNotLinkedError(err error) bool {
	return err != nil && strings.Contains(err.Error(), jitNotLinked)
}

// RefreshJitSettings re-reads the JIT settings of a resource whose state has a
// jit block. It skips the extra command when state has no JIT settings. When
// the vault has none, it returns a jit block with null values so the plan shows
// the drift. On error it returns existing unchanged together with the error.
func RefreshJitSettings(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration types.String, existing *CommonPamSettingsJitResourceModel) (*CommonPamSettingsJitResourceModel, error) {
	if !jitConfigured(existing) || !isSet(configuration) || configuration.ValueString() == "" {
		return existing, nil
	}
	remote, err := ReadJitSettings(ctx, apiManager, recordUID, configuration.ValueString())
	if err != nil {
		return existing, err
	}
	if remote == nil {
		return nullJit(), nil
	}
	remote.ElevationExpiry = keepEquivalentExpiry(remote.ElevationExpiry, existing.ElevationExpiry)
	return remote, nil
}

// dagContentUnreadable reports whether Commander could not decode the record's
// newest DAG data entry, which leaves pamSettingsEnabled and vertex_content
// unusable (see the Commander bug note at the top of this file).
func dagContentUnreadable(rec *utils.VaultRecordGetResponse) bool {
	return rec != nil && rec.DagDebug != nil && rec.DagDebug.ContentError != ""
}

// fallbackDagState rebuilds the pamSettingsEnabled and vertex_content inputs of
// the read from prior state, for use when dagContentUnreadable is true. Only
// the values Commander derives from that DAG entry are substituted
// (connection/tunnel enable, session/typescript recording, rotate on
// termination); everything else is still read from the API. The DAG edges are
// kept, so the configuration link is still read from the API.
func fallbackDagState(existing *CommonPamSettingsFieldResourceModel, dagDebug *utils.DagDebugResponse) (*utils.PamSettingsEnabledResponse, *utils.DagDebugResponse) {
	enabled := &utils.PamSettingsEnabledResponse{}
	vertex := &utils.DagDebugVertexContentResponse{}

	if existing.Tunnel != nil {
		enabled.Tunneling = boolPtrFromValue(existing.Tunnel.Enable)
	}
	if c := existing.Connection; c != nil {
		enabled.Connections = boolPtrFromValue(c.Enable)
		session, typescript, rotate := connectionRecordingFlags(c)
		enabled.SessionRecording = boolPtrFromValue(session)
		enabled.TypescriptRecording = boolPtrFromValue(typescript)
		vertex.RotateOnTermination = boolPtrFromValue(rotate)
	}

	fallback := &utils.DagDebugResponse{VertexContent: vertex}
	if dagDebug != nil {
		fallback.AllEdges = dagDebug.AllEdges
		fallback.ParentAclEdge = dagDebug.ParentAclEdge
	}
	return enabled, fallback
}

// connectionRecordingFlags returns the session recording, typescript recording
// and rotate-on-termination values of the connection's active protocol block.
func connectionRecordingFlags(c *CommonPamSettingsConnectionResourceModel) (session, typescript, rotate types.Bool) {
	session, typescript, rotate = types.BoolNull(), types.BoolNull(), types.BoolNull()
	common := func(f ConnectionCommonFields) {
		session, typescript, rotate = f.SessionRecording, f.TypescriptRecording, f.RotateOnTermination
	}
	switch {
	case c.Kubernetes != nil:
		common(c.Kubernetes.ConnectionCommonFields)
	case c.Mysql != nil:
		common(c.Mysql.ConnectionCommonFields)
	case c.PostgreSql != nil:
		common(c.PostgreSql.ConnectionCommonFields)
	case c.SqlServer != nil:
		common(c.SqlServer.ConnectionCommonFields)
	case c.Ssh != nil:
		common(c.Ssh.ConnectionCommonFields)
	case c.Telnet != nil:
		common(c.Telnet.ConnectionCommonFields)
	case c.Rdp != nil:
		session, rotate = c.Rdp.SessionRecording, c.Rdp.RotateOnTermination
	case c.Vnc != nil:
		session, rotate = c.Vnc.SessionRecording, c.Vnc.RotateOnTermination
	case c.MariaDb != nil:
		session, rotate = c.MariaDb.SessionRecording, c.MariaDb.RotateOnTermination
	case c.Oracle != nil:
		session, rotate = c.Oracle.SessionRecording, c.Oracle.RotateOnTermination
	}
	return session, typescript, rotate
}

func boolPtrFromValue(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}
