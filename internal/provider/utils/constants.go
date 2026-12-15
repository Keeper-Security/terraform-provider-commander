// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package utils

// Common Commander CLI commands.
const (
	CmdRecordAdd           = "record-add"
	CmdRecordUpdate        = "record-update"
	CmdRecordDelete        = "rm"
	CmdGet                 = "get"
	CmdMv                  = "mv"
	CmdPamTunnelEdit       = "pam tunnel edit"
	CmdPamConnectionEdit   = "pam connection edit"
	CmdPamConnectionJit    = "pam connection jit"
	CmdPamConnectionAi     = "pam connection ai"
	CmdPamWorkflow         = "pam workflow"
	CmdNsfGet              = "nsf-get"
	CmdNsfRecordAdd        = "nsf-record-add"
	CmdNsfRecordUpdate     = "nsf-record-update"
	CmdNsfRecordDelete     = "nsf-rm"
	CmdNsfMove             = "nsf-move"
	CmdPamActionSaaSConfig = "pam action saas config"
	CmdPamActionSaaSUpdate = "pam action saas update"
)

// Commander CLI command flags.
const (
	FlagFormatJSON = "--format json"
	FlagForce      = "--force"
	FlagQuiet      = "-q"
	FlagTitle      = "--title"
	FlagNotes      = "--notes"
	FlagRbiUrl     = "rbiUrl"
	FlagFolder     = "--folder"
	FlagRecordType = "--record-type"
	FlagRecord     = "--record"
	FlagIncludeDag = "--include-dag"
	FlagVerbose    = "--verbose"
	FlagOperation  = "--operation"
	FlagLabelsOff  = "--labels off"
)

// `pam connection jit` flags.
const (
	FlagCreateEphemeral       = "--create-ephemeral"
	FlagElevate               = "--elevate"
	FlagElevationMethod       = "--elevation-method"
	FlagElevationString       = "--elevation-string"
	FlagElevationExpiry       = "--elevation-expiry"
	FlagBaseDistinguishedName = "--base-distinguished-name"
	FlagEphemeralAccountType  = "--ephemeral-account-type"
	FlagPamDirectoryRecord    = "--pam-directory-record"
	FlagJitShow               = "--show"
	FlagJitRemove             = "--remove"
)

// `pam connection ai` (KeeperAI) flags.
const (
	FlagAiEnabled          = "--enabled"
	FlagAiSessionTerminate = "--session-terminate"
	FlagAiSet              = "--set"
	FlagAiUnset            = "--unset"
	FlagAiShow             = "--show"
	FlagAiRemove           = "--remove"
)

// PAM tunnel / connection CLI flags.
const (
	FlagConfiguration               = "--configuration"
	FlagAdminCredential             = "--admin-user"
	FlagLaunchCredential            = "--launch-user"
	FlagEnableTunneling             = "--enable-tunneling"
	FlagDisableTunneling            = "--disable-tunneling"
	FlagTunnelingOverridePort       = "--tunneling-override-port"
	FlagRemoveTunnelingOverridePort = "--remove-tunneling-override-port"
	FlagConnections                 = "--connections"
	FlagConnectionsRecording        = "--connections-recording"
	FlagTypescriptRecording         = "--typescript-recording"
	FlagKeyEvents                   = "--key-events"
	FlagProtocol                    = "--protocol"
	FlagRotateOnTermination         = "--rotate-on-termination"
	FlagPamSettings                 = "pamSettings"
)

// Commander CLI command flag values.
const (
	ValueOn      = "on"
	ValueOff     = "off"
	ValueDefault = "default"
)

// Vault Record Types.
const (
	RecordTypePamDatabase      = "pamDatabase"
	RecordTypePamDirectory     = "pamDirectory"
	RecordTypePamMachine       = "pamMachine"
	RecordTypePamUser          = "pamUser"
	RecordTypePamRemoteBrowser = "pamRemoteBrowser"
	RecordTypePamCloud         = "pamCloudResource"
)

// Common schema attribute descriptions.
const (
	EnterpriseManagedCompanySchemaAttributeDescription         = "Only applies to MSP accounts. Name or ID of the managed company to scope this resource or data source to. Omit to use the logged-in account context."
	EnterpriseManagedCompanySchemaAttributeMarkdownDescription = "Only applies to **MSP accounts**. **Name** or **ID** of the managed company to scope this resource or data source to. Omit to use the logged-in account context."
)

// Common Error summaries (first argument to AddError).
const (
	ERR_MSG_PROVIDER_CONFIGURATION_ERROR          = "Provider Configuration Error"
	ERR_MSG_INVALID_IMPORT_ID                     = "Invalid Import ID"
	ErrOpListVaultRecords                         = "Unable to list vault records for validation"
	ErrSummaryManagedCompanyCannotBeUpdated       = "Managed Company Cannot Be Updated"
	ErrSummarySyncDownFailed                      = "Sync Down Failed"
	ErrSummaryRecordDeleteFailed                  = "Record Delete Failed"
	ErrSummaryFetchVaultRecordFailed              = "Fetch Vault Record Failed"
	ErrSummaryMoveRecordFailed                    = "Move Record Failed"
	ErrSummaryNsfMoveRecordFailed                 = "Nsf Move Record Failed"
	ErrSummaryApplyPamSettingsFailed              = "Apply PAM Settings Failed"
	ErrSummaryApplyPamTunnelSettingsFailed        = "Apply PAM Tunnel Settings Failed"
	ErrSummaryApplyPamConnectionSettingsFailed    = "Apply PAM Connection Settings Failed"
	ErrSummaryApplyPamJitSettingsFailed           = "Apply PAM JIT Settings Failed"
	ErrSummaryReadPamJitSettingsFailed            = "Read PAM JIT Settings Failed"
	ErrSummaryApplyPamAiSettingsFailed            = "Apply PAM KeeperAI Settings Failed"
	ErrSummaryReadPamAiSettingsFailed             = "Read PAM KeeperAI Settings Failed"
	ErrSummaryApplyPamWorkflowFailed              = "Apply PAM Workflow Failed"
	ErrSummaryReadPamWorkflowFailed               = "Read PAM Workflow Failed"
	ErrSummaryApplyPamConnectionFieldUpdateFailed = "Apply PAM Connection Field Update Failed"
)

// Error details operation messages (second argument to ExecuteCommand and AddError; short description for logs).
const (
	ErrDetailManagedCompany     = "Cannot update the managed_company field. Once an EPM policy is created, the managed company cannot be changed. Remove and recreate the resource to use a different managed company."
	ErrDetailRecordDeleteFailed = "Something went wrong when deleting the record. Check the record UID or title and try again."
)
