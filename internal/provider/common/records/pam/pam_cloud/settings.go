// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamcloud

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	pamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	pamremotebrowser "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam/pam_remote_browser"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// pam_settings for PAM Cloud (pamCloudResource) records take the same
// connection settings as pam_remote_browser_settings on remote browser records
// and are applied with the same command:
//
//	pam rbi edit --record '<uid>' --configuration '<cfg>' [flags...]
//
// which accepts pamCloudResource in Commander builds that include the cloud
// support change (see the pam_settings description for the version).
//
// Differences from the remote browser resource:
//   - Only configured settings are sent. A setting removed from the
//     configuration is sent as `default` (or an empty value for lists), so an
//     unset boolean never silently turns a permission off.
//   - The audio and session persistence settings have no computed defaults.
//
// Commander cannot return everything for a cloud record: `get --include-dag`
// skips pamCloudResource, so configuration, remote_browser_isolation and
// connections_recording are kept from state and changes made outside Terraform
// are not detected. Every other setting is stored on the record's
// pamRemoteBrowserSettings field and is read back.

// PamSettingsModel maps pam_settings on PAM Cloud records.
type PamSettingsModel struct {
	Configuration types.String                                  `tfsdk:"configuration"`
	Connection    *PamConnectionModel                           `tfsdk:"connection"`
	Jit           *pamrecords.CommonPamSettingsJitResourceModel `tfsdk:"jit"`
	Ai            *pamrecords.CommonPamSettingsAiResourceModel  `tfsdk:"keeper_ai"`
	Workflow      *pamrecords.PamCloudWorkflowModel             `tfsdk:"workflow"`
}

// PamConnectionModel maps pam_settings.connection: the remote browser
// connection settings, without configuration and workflow.
type PamConnectionModel struct {
	RemoteBrowserIsolation types.Bool   `tfsdk:"remote_browser_isolation"`
	ConnectionsRecording   types.Bool   `tfsdk:"connections_recording"`
	KeyEvents              types.Bool   `tfsdk:"key_events"`
	AllowUrlNavigation     types.Bool   `tfsdk:"allow_url_navigation"`
	IgnoreServerCert       types.Bool   `tfsdk:"ignore_server_cert"`
	AllowedUrls            types.Set    `tfsdk:"allowed_urls"`
	AllowedResourceUrls    types.Set    `tfsdk:"allowed_resource_urls"`
	AutoFillTargets        types.Set    `tfsdk:"auto_fill_targets"`
	AutoFillCredentials    types.String `tfsdk:"auto_fill_credentials"`
	AllowCopy              types.Bool   `tfsdk:"allow_copy"`
	AllowPaste             types.Bool   `tfsdk:"allow_paste"`
	ClipboardDataSizeLimit types.String `tfsdk:"clipboard_data_size_limit"`
	DisableAudio           types.Bool   `tfsdk:"disable_audio"`
	AudioChannels          types.Int32  `tfsdk:"audio_channels"`
	AudioBitDepth          types.Int64  `tfsdk:"audio_bit_depth"`
	AudioSampleRate        types.Int64  `tfsdk:"audio_sample_rate"`
	SessionPersistence     types.String `tfsdk:"session_persistence"`
	AllowFileUploads       types.Bool   `tfsdk:"allow_file_uploads"`
	AllowFileDownloads     types.Bool   `tfsdk:"allow_file_downloads"`
	AllowSupplyUser        types.Bool   `tfsdk:"allow_supply_user"`
	SuppressJsDialogs      types.Bool   `tfsdk:"suppress_js_dialogs"`
	AcceptedLanguageCodes  types.String `tfsdk:"accepted_language_codes"`
}

// ---------------------------------------------------------------------------
// Schema
// ---------------------------------------------------------------------------

// connectionAttributes returns the remote browser connection attributes with
// the computed defaults removed: for cloud records an unset attribute stays
// unset instead of being sent to Commander.
func connectionAttributes() map[string]schema.Attribute {
	attrs := pamremotebrowser.ConnectionAttributes()
	if a, ok := attrs["audio_channels"].(schema.Int32Attribute); ok {
		a.Computed, a.Default = false, nil
		attrs["audio_channels"] = a
	}
	for _, name := range []string{"audio_bit_depth", "audio_sample_rate"} {
		if a, ok := attrs[name].(schema.Int64Attribute); ok {
			a.Computed, a.Default = false, nil
			attrs[name] = a
		}
	}
	if a, ok := attrs["session_persistence"].(schema.StringAttribute); ok {
		a.Computed, a.Default = false, nil
		attrs["session_persistence"] = a
	}
	attrs["suppress_js_dialogs"] = schema.BoolAttribute{
		Optional:            true,
		Description:         ConnectionSuppressJsDialogsDescription,
		MarkdownDescription: ConnectionSuppressJsDialogsMarkdownDescription,
	}
	attrs["accepted_language_codes"] = schema.StringAttribute{
		Optional:            true,
		Description:         ConnectionAcceptedLanguageCodesDescription,
		MarkdownDescription: ConnectionAcceptedLanguageCodesMarkdownDescription,
		Validators:          []validator.String{utils.StringMinLengthValidator("Accepted Language Codes", 1, true)},
	}
	return attrs
}

// PamSettingsBlock returns the pam_settings block for PAM Cloud records.
func PamSettingsBlock() schema.SingleNestedBlock {
	return schema.SingleNestedBlock{
		Description:         PamSettingsDescription,
		MarkdownDescription: PamSettingsMarkdownDescription,
		Validators:          []validator.Object{pamrecords.PamSettingsRequiredFieldsValidator(), KeeperAiRequiresRecordingValidator()},
		Attributes: map[string]schema.Attribute{
			"configuration": schema.StringAttribute{
				Optional:            true,
				Description:         PamSettingsConfigurationDescription,
				MarkdownDescription: PamSettingsConfigurationMarkdownDescription,
				Validators:          []validator.String{utils.StringMinLengthValidator("Configuration", 1, true)},
			},
		},
		Blocks: map[string]schema.Block{
			"connection": schema.SingleNestedBlock{
				Description:         PamSettingsConnectionDescription,
				MarkdownDescription: PamSettingsConnectionMarkdownDescription,
				Attributes:          connectionAttributes(),
			},
			"keeper_ai": pamrecords.CommonPamSettingsAiBlock(),
			"workflow":  pamrecords.PamCloudSettingsWorkflowBlock(),
			"jit": schema.SingleNestedBlock{
				Description:         pamrecords.PamSettingsJitDescription,
				MarkdownDescription: pamrecords.PamSettingsJitMarkdownDescription,
				Attributes:          pamrecords.CommonPamSettingsJitSchema(),
				Validators:          pamrecords.JitValidators(),
			},
		},
	}
}

// PamSettingsDataSourceAttribute returns the computed pam_settings attribute
// for PAM Cloud data sources. configuration, remote_browser_isolation and
// connections_recording cannot be read from Commander and are always null.
func PamSettingsDataSourceAttribute() dschema.SingleNestedAttribute {
	return dschema.SingleNestedAttribute{
		Computed:            true,
		Description:         PamSettingsDataSourceDescription,
		MarkdownDescription: PamSettingsDataSourceMarkdownDescription,
		Attributes: map[string]dschema.Attribute{
			"configuration": dschema.StringAttribute{Computed: true, Description: PamSettingsConfigurationDescription, MarkdownDescription: PamSettingsConfigurationMarkdownDescription},
			"connection": dschema.SingleNestedAttribute{
				Computed:            true,
				Description:         PamSettingsConnectionDescription,
				MarkdownDescription: PamSettingsConnectionMarkdownDescription,
				Attributes:          connectionDataSourceAttributes(),
			},
			"jit":       pamrecords.PamSettingsJitDataSourceAttribute(),
			"keeper_ai": pamrecords.PamSettingsAiDataSourceAttribute(),
			"workflow":  pamrecords.PamCloudWorkflowDataSourceAttribute(),
		},
	}
}

// ---------------------------------------------------------------------------
// Apply
// ---------------------------------------------------------------------------

func isSet(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

func onOff(v bool) string {
	if v {
		return utils.ValueOn
	}
	return utils.ValueOff
}

func configurationOf(m *PamSettingsModel) string {
	if m == nil || !isSet(m.Configuration) {
		return ""
	}
	return m.Configuration.ValueString()
}

func connectionOf(m *PamSettingsModel) *PamConnectionModel {
	if m == nil || m.Connection == nil {
		return &PamConnectionModel{
			RemoteBrowserIsolation: types.BoolNull(), ConnectionsRecording: types.BoolNull(), KeyEvents: types.BoolNull(),
			AllowUrlNavigation: types.BoolNull(), IgnoreServerCert: types.BoolNull(),
			AllowedUrls: types.SetNull(types.StringType), AllowedResourceUrls: types.SetNull(types.StringType),
			AutoFillTargets: types.SetNull(types.StringType), AutoFillCredentials: types.StringNull(),
			AllowCopy: types.BoolNull(), AllowPaste: types.BoolNull(), ClipboardDataSizeLimit: types.StringNull(),
			DisableAudio: types.BoolNull(), AudioChannels: types.Int32Null(), AudioBitDepth: types.Int64Null(),
			AudioSampleRate: types.Int64Null(), SessionPersistence: types.StringNull(),
			AllowFileUploads: types.BoolNull(), AllowFileDownloads: types.BoolNull(), AllowSupplyUser: types.BoolNull(),
			SuppressJsDialogs: types.BoolNull(), AcceptedLanguageCodes: types.StringNull(),
		}
	}
	return m.Connection
}

func setValues(s types.Set) []string {
	var out []string
	if !isSet(s) {
		return out
	}
	for _, e := range s.Elements() {
		if v, ok := e.(types.String); ok && isSet(v) {
			out = append(out, v.ValueString())
		}
	}
	sort.Strings(out)
	return out
}

// toggleFlag returns `<flag> on|off` for a set value, `<flag> default` when
// the value was removed, and "" when nothing changed.
func toggleFlag(flag string, plan, state types.Bool) string {
	switch {
	case plan.Equal(state):
		return ""
	case isSet(plan):
		return fmt.Sprintf("%s %s", flag, onOff(plan.ValueBool()))
	case isSet(state):
		return fmt.Sprintf("%s %s", flag, utils.ValueDefault)
	}
	return ""
}

// listFlags returns one `<flag>='<value>'` per value, or `<flag>=”` to clear.
func listFlags(flag string, plan, state types.Set) []string {
	if plan.Equal(state) {
		return nil
	}
	values := setValues(plan)
	if len(values) == 0 {
		return []string{utils.FlagArg(flag, "")}
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, utils.FlagArg(flag, v))
	}
	return out
}

// connectionFlags returns the `pam rbi edit` flags that move the connection
// settings from state to plan.
func connectionFlags(plan, state *PamConnectionModel) []string {
	var flags []string
	add := func(f ...string) {
		for _, x := range f {
			if x != "" {
				flags = append(flags, x)
			}
		}
	}
	add(
		toggleFlag(pamremotebrowser.FlagRemoteBrowserIsolation, plan.RemoteBrowserIsolation, state.RemoteBrowserIsolation),
		toggleFlag(pamremotebrowser.FlagConnectionsRecording, plan.ConnectionsRecording, state.ConnectionsRecording),
		toggleFlag(pamremotebrowser.FlagKeyEvents, plan.KeyEvents, state.KeyEvents),
		toggleFlag(pamremotebrowser.FlagAllowURLNavigation, plan.AllowUrlNavigation, state.AllowUrlNavigation),
		toggleFlag(pamremotebrowser.FlagIgnoreServerCert, plan.IgnoreServerCert, state.IgnoreServerCert),
		toggleFlag(pamremotebrowser.FlagAllowFileUploads, plan.AllowFileUploads, state.AllowFileUploads),
		toggleFlag(pamremotebrowser.FlagAllowFileDownloads, plan.AllowFileDownloads, state.AllowFileDownloads),
		toggleFlag(pamremotebrowser.FlagAllowSupplyUser, plan.AllowSupplyUser, state.AllowSupplyUser),
		toggleFlag(pamremotebrowser.FlagAllowCopy, plan.AllowCopy, state.AllowCopy),
		toggleFlag(pamremotebrowser.FlagAllowPaste, plan.AllowPaste, state.AllowPaste),
		toggleFlag(pamremotebrowser.FlagDisableAudio, plan.DisableAudio, state.DisableAudio),
		toggleFlag(FlagSuppressJsDialogs, plan.SuppressJsDialogs, state.SuppressJsDialogs),
	)
	add(listFlags(pamremotebrowser.FlagAllowedURLs, plan.AllowedUrls, state.AllowedUrls)...)
	add(listFlags(pamremotebrowser.FlagAllowedResourceURLs, plan.AllowedResourceUrls, state.AllowedResourceUrls)...)
	add(listFlags(pamremotebrowser.FlagAutofillTargets, plan.AutoFillTargets, state.AutoFillTargets)...)

	if !plan.AutoFillCredentials.Equal(state.AutoFillCredentials) {
		// Commander cannot unlink an autofill credential; an empty value only
		// clears the targets, exactly as for remote browser records.
		add(utils.FlagArg(pamremotebrowser.FlagAutofillCredentials, plan.AutoFillCredentials.ValueString()))
	}
	if !plan.ClipboardDataSizeLimit.Equal(state.ClipboardDataSizeLimit) {
		limit := utils.ValueDefault
		if isSet(plan.ClipboardDataSizeLimit) {
			limit = strings.ToLower(plan.ClipboardDataSizeLimit.ValueString())
		}
		add(fmt.Sprintf("%s %s", pamremotebrowser.FlagClipboardBufferSize, limit))
	}
	if !plan.AcceptedLanguageCodes.Equal(state.AcceptedLanguageCodes) {
		// A removed value is sent as `default`, which unsets it in Commander.
		codes := utils.ValueDefault
		if isSet(plan.AcceptedLanguageCodes) {
			codes = plan.AcceptedLanguageCodes.ValueString()
		}
		add(utils.FlagArg(FlagAcceptedLanguageCodes, codes))
	}
	if !plan.SessionPersistence.Equal(state.SessionPersistence) {
		value := utils.ValueDefault
		if isSet(plan.SessionPersistence) {
			value = plan.SessionPersistence.ValueString()
		}
		add(fmt.Sprintf("%s %s", pamremotebrowser.FlagSessionPersistence, value))
	}
	// The numeric audio settings cannot be cleared in Commander: only a set
	// value is sent, and removing one leaves the stored value in place.
	if isSet(plan.AudioChannels) && !plan.AudioChannels.Equal(state.AudioChannels) {
		add(fmt.Sprintf("%s %d", pamremotebrowser.FlagAudioChannels, plan.AudioChannels.ValueInt32()))
	}
	if isSet(plan.AudioBitDepth) && !plan.AudioBitDepth.Equal(state.AudioBitDepth) {
		add(fmt.Sprintf("%s %d", pamremotebrowser.FlagAudioBitDepth, plan.AudioBitDepth.ValueInt64()))
	}
	if isSet(plan.AudioSampleRate) && !plan.AudioSampleRate.Equal(state.AudioSampleRate) {
		add(fmt.Sprintf("%s %d", pamremotebrowser.FlagAudioSampleRate, plan.AudioSampleRate.ValueInt64()))
	}
	return flags
}

// PamSettingsCommand returns the `pam rbi edit` command that moves the cloud
// record from state to plan, or "" when nothing changed. With only a
// configuration it links the record to it.
func PamSettingsCommand(recordUID string, plan, state *PamSettingsModel) string {
	configuration := configurationOf(plan)
	if configuration == "" {
		// pam_settings removed: turn remote browser isolation off if it was on.
		configuration = configurationOf(state)
		if configuration == "" || !isSet(connectionOf(state).RemoteBrowserIsolation) || !connectionOf(state).RemoteBrowserIsolation.ValueBool() {
			return ""
		}
		return strings.Join([]string{pamremotebrowser.CmdPamRbiEdit, utils.FlagArg(pamremotebrowser.FlagRecord, recordUID),
			utils.FlagArg(pamremotebrowser.FlagConfiguration, configuration),
			fmt.Sprintf("%s %s", pamremotebrowser.FlagRemoteBrowserIsolation, utils.ValueOff)}, " ")
	}

	flags := connectionFlags(connectionOf(plan), connectionOf(state))
	if len(flags) == 0 && state != nil && configurationOf(state) == configuration {
		return ""
	}
	parts := []string{pamremotebrowser.CmdPamRbiEdit, utils.FlagArg(pamremotebrowser.FlagRecord, recordUID),
		utils.FlagArg(pamremotebrowser.FlagConfiguration, configuration)}
	return strings.Join(append(parts, flags...), " ")
}

// ApplyPamSettings applies pam_settings to a PAM Cloud record: the connection
// settings (and the configuration link) with `pam rbi edit`, then the JIT
// settings with `pam connection jit`, which needs the configuration link.
func ApplyPamSettings(ctx context.Context, apiManager *api.ApiManager, recordUID string, plan, state *PamSettingsModel) error {
	if command := PamSettingsCommand(recordUID, plan, state); command != "" {
		if _, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamSettingsFailed); err != nil {
			return err
		}
	}
	if err := applyJit(ctx, apiManager, recordUID, plan, state); err != nil {
		return err
	}
	if err := applyAi(ctx, apiManager, recordUID, plan, state); err != nil {
		return err
	}
	return applyWorkflow(ctx, apiManager, recordUID, plan, state)
}

// workflowOf returns the workflow block of m, or nil.
func workflowOf(m *PamSettingsModel) *pamrecords.PamCloudWorkflowModel {
	if m == nil {
		return nil
	}
	return m.Workflow
}

// applyWorkflow moves the record's workflow from state to plan with
// `pam workflow`. The workflow is stored by the Keeper router, so it does not
// depend on the configuration link. ApplyWorkflow fills in what Commander
// stored (the time zone) in plan.Workflow; when pam_settings is removed the
// workflow is deleted.
func applyWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string, plan, state *PamSettingsModel) error {
	return pamrecords.ApplyCloudWorkflow(ctx, apiManager, recordUID, workflowOf(plan), workflowOf(state))
}

// jitOf returns the jit block of m, or nil.
func jitOf(m *PamSettingsModel) *pamrecords.CommonPamSettingsJitResourceModel {
	if m == nil {
		return nil
	}
	return m.Jit
}

// jitChange decides what to do with the JIT settings: the configuration to run
// `pam connection jit` against and the state to compare with. run is false
// when nothing needs to be sent. A changed configuration starts from nothing,
// because the settings belong to the configuration link.
func jitChange(plan, state *PamSettingsModel) (configuration string, planJit, stateJit *pamrecords.CommonPamSettingsJitResourceModel, run bool) {
	planJit, stateJit = jitOf(plan), jitOf(state)
	configuration = configurationOf(plan)
	if plan == nil {
		// pam_settings removed: remove the JIT settings from the old link.
		configuration = configurationOf(state)
		return configuration, nil, stateJit, pamrecords.JitConfigured(stateJit) && configuration != ""
	}
	if configuration == "" {
		return "", planJit, stateJit, false
	}
	if configurationOf(state) != configuration {
		return configuration, planJit, nil, pamrecords.JitConfigured(planJit)
	}
	return configuration, planJit, stateJit, pamrecords.JitSettingsNeedApply(planJit, stateJit)
}

// aiOf returns the keeper_ai block of m, or nil.
func aiOf(m *PamSettingsModel) *pamrecords.CommonPamSettingsAiResourceModel {
	if m == nil {
		return nil
	}
	return m.Ai
}

// aiChange decides what to do with the KeeperAI settings, as jitChange does for
// JIT: the configuration to run `pam connection ai` against and the state to
// compare with. A changed configuration starts from nothing, because the
// settings belong to the configuration link.
func aiChange(plan, state *PamSettingsModel) (configuration string, planAi, stateAi *pamrecords.CommonPamSettingsAiResourceModel, run bool) {
	planAi, stateAi = aiOf(plan), aiOf(state)
	configuration = configurationOf(plan)
	if plan == nil {
		// pam_settings removed: remove the settings from the old link.
		configuration = configurationOf(state)
		return configuration, nil, stateAi, pamrecords.AiConfigured(stateAi) && configuration != ""
	}
	if configuration == "" {
		return "", planAi, stateAi, false
	}
	if configurationOf(state) != configuration {
		return configuration, planAi, nil, pamrecords.AiConfigured(planAi)
	}
	return configuration, planAi, stateAi, pamrecords.AiSettingsNeedApply(planAi, stateAi)
}

func applyAi(ctx context.Context, apiManager *api.ApiManager, recordUID string, plan, state *PamSettingsModel) error {
	configuration, planAi, stateAi, run := aiChange(plan, state)
	if !run {
		return nil
	}
	return pamrecords.ApplyAiSettings(ctx, apiManager, recordUID, configuration, planAi, stateAi)
}

func applyJit(ctx context.Context, apiManager *api.ApiManager, recordUID string, plan, state *PamSettingsModel) error {
	configuration, planJit, stateJit, run := jitChange(plan, state)
	if !run {
		return nil
	}
	return pamrecords.ApplyJitSettings(ctx, apiManager, recordUID, configuration, planJit, stateJit)
}

// ---------------------------------------------------------------------------
// Read
// ---------------------------------------------------------------------------

// remoteConnection reads the connection settings stored on the record's
// pamRemoteBrowserSettings field, or nil when the field is empty.
func remoteConnection(ctx context.Context, rec *utils.VaultRecordGetResponse) *PamConnectionModel {
	var tmp pamremotebrowser.PamRemoteBrowserResourceModel
	_ = pamremotebrowser.MapVaultRecordGetResponseToPamRemoteBrowserModel(ctx, rec, &tmp)
	r := tmp.PamRemoteBrowserSettings
	if r == nil {
		return nil
	}
	stored := storedConnection(rec)
	return &PamConnectionModel{
		// Not stored on the record: Commander keeps them in the PAM graph.
		RemoteBrowserIsolation: types.BoolNull(),
		ConnectionsRecording:   types.BoolNull(),
		KeyEvents:              r.KeyEvents,
		AllowUrlNavigation:     r.AllowUrlNavigation,
		IgnoreServerCert:       r.IgnoreServerCert,
		AllowedUrls:            r.AllowedUrls,
		AllowedResourceUrls:    r.AllowedResourceUrls,
		AutoFillTargets:        r.AutoFillTargets,
		AutoFillCredentials:    r.AutoFillCredentials,
		AllowCopy:              r.AllowCopy,
		AllowPaste:             r.AllowPaste,
		ClipboardDataSizeLimit: r.ClipboardDataSizeLimit,
		DisableAudio:           r.DisableAudio,
		AudioChannels:          r.AudioChannels,
		AudioBitDepth:          r.AudioBitDepth,
		AudioSampleRate:        r.AudioSampleRate,
		SessionPersistence:     r.SessionPersistence,
		AllowFileUploads:       r.AllowFileUploads,
		AllowFileDownloads:     r.AllowFileDownloads,
		AllowSupplyUser:        r.AllowSupplyUser,
		SuppressJsDialogs:      types.BoolValue(stored.SuppressJsDialogs),
		AcceptedLanguageCodes:  stringOrNull(stored.AcceptLanguage),
	}
}

// keepNullBool keeps a setting that is not in the configuration null while
// Commander reports its default, so an unset setting does not show as drift.
func keepNullBool(remote, existing types.Bool, commanderDefault bool) types.Bool {
	if !isSet(existing) && isSet(remote) && remote.ValueBool() == commanderDefault {
		return types.BoolNull()
	}
	return remote
}

// keepNullSet reports an empty list as null: Commander returns an empty value
// for a list that is not set.
func keepNullSet(remote types.Set) types.Set {
	if !isSet(remote) || len(remote.Elements()) == 0 {
		return types.SetNull(types.StringType)
	}
	return remote
}

func keepNullString(remote, existing types.String, defaults ...string) types.String {
	if !isSet(remote) {
		return types.StringNull()
	}
	if !isSet(existing) {
		for _, d := range defaults {
			if remote.ValueString() == d {
				return types.StringNull()
			}
		}
	}
	return remote
}

// shapeLike keeps what the configuration left unset (existing) null while
// Commander reports its default for it. Values the configuration sets are
// reported as stored, so a change made outside Terraform shows as drift.
func shapeLike(remote, existing *PamConnectionModel) *PamConnectionModel {
	out := *remote
	out.KeyEvents = keepNullBool(remote.KeyEvents, existing.KeyEvents, false)
	out.AllowUrlNavigation = keepNullBool(remote.AllowUrlNavigation, existing.AllowUrlNavigation, false)
	out.IgnoreServerCert = keepNullBool(remote.IgnoreServerCert, existing.IgnoreServerCert, false)
	out.AllowFileUploads = keepNullBool(remote.AllowFileUploads, existing.AllowFileUploads, false)
	out.AllowFileDownloads = keepNullBool(remote.AllowFileDownloads, existing.AllowFileDownloads, false)
	out.AllowSupplyUser = keepNullBool(remote.AllowSupplyUser, existing.AllowSupplyUser, false)
	out.SuppressJsDialogs = keepNullBool(remote.SuppressJsDialogs, existing.SuppressJsDialogs, false)
	out.AcceptedLanguageCodes = keepNullString(remote.AcceptedLanguageCodes, existing.AcceptedLanguageCodes)
	out.AllowCopy = keepNullBool(remote.AllowCopy, existing.AllowCopy, true)
	out.AllowPaste = keepNullBool(remote.AllowPaste, existing.AllowPaste, true)
	out.DisableAudio = keepNullBool(remote.DisableAudio, existing.DisableAudio, false)
	out.AllowedUrls = keepNullSet(remote.AllowedUrls)
	out.AllowedResourceUrls = keepNullSet(remote.AllowedResourceUrls)
	out.AutoFillTargets = keepNullSet(remote.AutoFillTargets)
	out.AutoFillCredentials = keepNullString(remote.AutoFillCredentials, existing.AutoFillCredentials)
	out.ClipboardDataSizeLimit = keepNullString(remote.ClipboardDataSizeLimit, existing.ClipboardDataSizeLimit)
	out.SessionPersistence = keepNullString(remote.SessionPersistence, existing.SessionPersistence, "", "none")
	// Not configured: do not report what Commander stores (or its zero values).
	if !isSet(existing.AudioChannels) {
		out.AudioChannels = types.Int32Null()
	}
	if !isSet(existing.AudioBitDepth) {
		out.AudioBitDepth = types.Int64Null()
	}
	if !isSet(existing.AudioSampleRate) {
		out.AudioSampleRate = types.Int64Null()
	}
	// Commander cannot return these for a cloud record: keep them from state.
	out.RemoteBrowserIsolation = existing.RemoteBrowserIsolation
	out.ConnectionsRecording = existing.ConnectionsRecording
	return &out
}

// refreshPamSettings maps the record onto pam_settings for a resource, keeping
// existing (state) for what Commander cannot return. It returns nil when
// pam_settings is not in state, so a record configured elsewhere shows no drift.
func refreshPamSettings(ctx context.Context, rec *utils.VaultRecordGetResponse, existing *PamSettingsModel) *PamSettingsModel {
	if existing == nil {
		return nil
	}
	// The JIT, KeeperAI and workflow settings are not on the record: the resource read refreshes them.
	out := &PamSettingsModel{Configuration: existing.Configuration, Jit: existing.Jit, Ai: existing.Ai, Workflow: existing.Workflow}
	if existing.Connection != nil {
		remote := remoteConnection(ctx, rec)
		if remote == nil {
			// The field is empty in the vault: every configured value shows as drift.
			remote = connectionOf(nil)
		}
		out.Connection = shapeLike(remote, existing.Connection)
	}
	return out
}

// PamSettingsFromRecord maps the record onto pam_settings for a data source.
// Only what Commander stores on the record is reported; configuration,
// remote_browser_isolation and connections_recording are null.
func PamSettingsFromRecord(ctx context.Context, rec *utils.VaultRecordGetResponse) *PamSettingsModel {
	remote := remoteConnection(ctx, rec)
	if remote == nil {
		return nil
	}
	for _, set := range []*types.Set{&remote.AllowedUrls, &remote.AllowedResourceUrls, &remote.AutoFillTargets} {
		if !isSet(*set) || len(set.Elements()) == 0 {
			*set = types.SetNull(types.StringType)
		}
	}
	return &PamSettingsModel{Configuration: types.StringNull(), Connection: remote}
}

// EmptyPamSettings returns pam_settings with every value null, for a data
// source whose record has settings that are not stored on the record itself.
func EmptyPamSettings() *PamSettingsModel {
	return &PamSettingsModel{Configuration: types.StringNull()}
}

// connectionDataSourceAttributes returns the computed connection attributes of
// the cloud data sources: the remote browser ones plus the two only cloud
// records expose.
func connectionDataSourceAttributes() map[string]dschema.Attribute {
	attrs := pamremotebrowser.ConnectionDataSourceAttributes()
	attrs["suppress_js_dialogs"] = dschema.BoolAttribute{
		Computed:            true,
		Description:         ConnectionSuppressJsDialogsDescription,
		MarkdownDescription: ConnectionSuppressJsDialogsMarkdownDescription,
	}
	attrs["accepted_language_codes"] = dschema.StringAttribute{
		Computed:            true,
		Description:         ConnectionAcceptedLanguageCodesDescription,
		MarkdownDescription: ConnectionAcceptedLanguageCodesMarkdownDescription,
	}
	return attrs
}

// storedConnection returns the connection stored on the record's
// pamRemoteBrowserSettings field, for the settings the remote browser mapping
// does not carry. It is empty when the field is missing or unreadable.
func storedConnection(rec *utils.VaultRecordGetResponse) utils.PamRemoteBrowserSettingsFieldConnectionResponse {
	for _, f := range rec.Fields {
		if f.Type != "pamRemoteBrowserSettings" {
			continue
		}
		var entries []utils.PamRemoteBrowserSettingsFieldResponse
		if err := json.Unmarshal(f.Value, &entries); err == nil && len(entries) > 0 {
			return entries[0].Connection
		}
	}
	return utils.PamRemoteBrowserSettingsFieldConnectionResponse{}
}

func stringOrNull(s string) types.String {
	if strings.TrimSpace(s) == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}
