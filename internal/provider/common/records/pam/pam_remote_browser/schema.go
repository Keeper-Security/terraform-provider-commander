// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamremotebrowser

import (
	pamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int32default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SharedAttributes returns the PAM Remote Browser resource attribute map
// shared between classic and new resources. Callers add any share-extension
// attribute separately.
func SharedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			Description:         IDDescription,
			MarkdownDescription: IDMarkdownDescription,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"title": schema.StringAttribute{
			Required:            true,
			Description:         TitleDescription,
			MarkdownDescription: TitleMarkdownDescription,
			Validators: []validator.String{
				utils.StringMinLengthValidator("Title", 1, false),
			},
		},
		"url": schema.StringAttribute{
			Required:            true,
			Description:         URLDescription,
			MarkdownDescription: URLMarkdownDescription,
			Validators: []validator.String{
				utils.StringMinLengthValidator("URL", 1, false),
			},
		},
		"notes": schema.StringAttribute{
			Optional:            true,
			Description:         NotesDescription,
			MarkdownDescription: NotesMarkdownDescription,
			Validators: []validator.String{
				utils.StringMinLengthValidator("Notes", 0, true),
			},
		},
		"folder_location": schema.StringAttribute{
			Optional:            true,
			Description:         FolderDescription,
			MarkdownDescription: FolderMarkdownDescription,
			Validators: []validator.String{
				utils.StringMinLengthValidator("Folder Location", 1, true),
			},
		},
		"pam_remote_browser_settings": schema.SingleNestedAttribute{
			Optional:            true,
			Description:         PamRemoteBrowserSettingsDescription,
			MarkdownDescription: PamRemoteBrowserSettingsMarkdownDescription,
			Attributes:          settingsAttributes(),
		},
	}
}

// settingsAttributes returns every attribute of pam_remote_browser_settings.
func settingsAttributes() map[string]schema.Attribute {
	attrs := ConnectionAttributes()
	attrs["workflow"] = pamrecords.PamWorkflowAttribute()
	attrs["configuration"] = schema.StringAttribute{
		Required:            true,
		Description:         SettingsConfigurationDescription,
		MarkdownDescription: SettingsConfigurationMarkdownDescription,
		Validators: []validator.String{
			utils.StringMinLengthValidator("PAM Configuration UID", 1, false),
		},
	}
	return attrs
}

// ConnectionAttributes returns the remote browser connection settings: every
// pam_remote_browser_settings attribute except configuration and workflow.
// PAM Cloud records reuse them, since they are applied with the same
// `pam rbi edit` command.
func ConnectionAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"remote_browser_isolation": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsRemoteBrowserIsolationDescription,
			MarkdownDescription: SettingsRemoteBrowserIsolationMarkdownDescription,
		},
		"connections_recording": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsConnectionsRecordingDescription,
			MarkdownDescription: SettingsConnectionsRecordingMarkdownDescription,
		},
		"key_events": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsKeyEventsDescription,
			MarkdownDescription: SettingsKeyEventsMarkdownDescription,
		},
		"allow_url_navigation": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsAllowURLNavigationDescription,
			MarkdownDescription: SettingsAllowURLNavigationMarkdownDescription,
		},
		"ignore_server_cert": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsIgnoreServerCertDescription,
			MarkdownDescription: SettingsIgnoreServerCertMarkdownDescription,
		},
		"allowed_urls": schema.SetAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			Description:         SettingsAllowedURLsDescription,
			MarkdownDescription: SettingsAllowedURLsMarkdownDescription,
			Validators: []validator.Set{
				utils.SetNotEmptyValidator("Allowed URLs"),
				utils.SetNoEmptyStringsValidator("Allowed URLs"),
			},
		},
		"allowed_resource_urls": schema.SetAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			Description:         SettingsAllowedResourceURLsDescription,
			MarkdownDescription: SettingsAllowedResourceURLsMarkdownDescription,
			Validators: []validator.Set{
				utils.SetNotEmptyValidator("Allowed Resource URLs"),
				utils.SetNoEmptyStringsValidator("Allowed Resource URLs"),
			},
		},
		"auto_fill_targets": schema.SetAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			Description:         SettingsAutoFillTargetsDescription,
			MarkdownDescription: SettingsAutoFillTargetsMarkdownDescription,
			Validators: []validator.Set{
				utils.SetNotEmptyValidator("Auto-fill Targets"),
				utils.SetNoEmptyStringsValidator("Auto-fill Targets"),
			},
		},
		"auto_fill_credentials": schema.StringAttribute{
			Optional:            true,
			Description:         SettingsAutoFillCredentialsDescription,
			MarkdownDescription: SettingsAutoFillCredentialsMarkdownDescription,
			Validators: []validator.String{
				utils.StringMinLengthValidator("Auto-fill Credentials", 1, true),
			},
		},
		"allow_copy": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsAllowCopyDescription,
			MarkdownDescription: SettingsAllowCopyMarkdownDescription,
		},
		"allow_paste": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsAllowPasteDescription,
			MarkdownDescription: SettingsAllowPasteMarkdownDescription,
		},
		"clipboard_data_size_limit": schema.StringAttribute{
			Optional:            true,
			Description:         pamrecords.ConnectionClipboardDataSizeLimitDescription,
			MarkdownDescription: pamrecords.ConnectionClipboardDataSizeLimitMarkdownDescription,
			Validators: []validator.String{
				utils.StringOneOfValidator("Clipboard Data Size Limit", []string{"256KB", "1MB", "10MB", "50MB"}, true),
			},
		},
		"disable_audio": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsDisableAudioDescription,
			MarkdownDescription: SettingsDisableAudioMarkdownDescription,
		},
		"audio_channels": schema.Int32Attribute{
			Computed:            true,
			Optional:            true,
			Description:         SettingsAudioChannelsDescription,
			MarkdownDescription: SettingsAudioChannelsMarkdownDescription,
			Validators: []validator.Int32{
				AudioChannelsValidator{},
			},
			Default: int32default.StaticInt32(2),
		},
		"audio_bit_depth": schema.Int64Attribute{
			Computed:            true,
			Optional:            true,
			Description:         SettingsAudioBitDepthDescription,
			MarkdownDescription: SettingsAudioBitDepthMarkdownDescription,
			Validators: []validator.Int64{
				AudioBitDepthValidator{},
			},
			Default: int64default.StaticInt64(16),
		},
		"audio_sample_rate": schema.Int64Attribute{
			Computed:            true,
			Optional:            true,
			Description:         SettingsAudioSampleRateDescription,
			MarkdownDescription: SettingsAudioSampleRateMarkdownDescription,
			Default:             int64default.StaticInt64(44100),
		},
		"session_persistence": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString("none"),
			Description:         SettingsSessionPersistenceDescription,
			MarkdownDescription: SettingsSessionPersistenceMarkdownDescription,
			Validators: []validator.String{
				utils.StringOneOfValidator("Session Persistence", []string{"none", "user", "resource"}, true),
			},
		},
		"allow_file_uploads": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsAllowFileUploadsDescription,
			MarkdownDescription: SettingsAllowFileUploadsMarkdownDescription,
		},
		"allow_file_downloads": schema.BoolAttribute{
			Optional:            true,
			Description:         SettingsAllowFileDownloadsDescription,
			MarkdownDescription: SettingsAllowFileDownloadsMarkdownDescription,
		},
		"allow_supply_user": schema.BoolAttribute{
			Optional:            true,
			Description:         pamrecords.ConnectionAllowSupplyUserDescription,
			MarkdownDescription: pamrecords.ConnectionAllowSupplyUserMarkdownDescription,
		},
	}
}

// SharedDataSourceAttributes returns computed PAM Remote Browser data source
// attributes shared between classic and new data sources. Callers add the lookup
// key (e.g. remote_browser) and share-extension attributes separately.
func SharedDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"id": dschema.StringAttribute{
			Computed:            true,
			Description:         IDDescription,
			MarkdownDescription: IDMarkdownDescription,
		},
		"title": dschema.StringAttribute{
			Computed:            true,
			Description:         TitleDescription,
			MarkdownDescription: TitleMarkdownDescription,
		},
		"url": dschema.StringAttribute{
			Computed:            true,
			Description:         URLDescription,
			MarkdownDescription: URLMarkdownDescription,
		},
		"notes": dschema.StringAttribute{
			Computed:            true,
			Description:         NotesDescription,
			MarkdownDescription: NotesMarkdownDescription,
		},
		"folder_location": dschema.StringAttribute{
			Computed:            true,
			Description:         FolderDescription,
			MarkdownDescription: FolderMarkdownDescription,
		},
		"pam_remote_browser_settings": dschema.SingleNestedAttribute{
			Computed:            true,
			Optional:            true,
			Description:         PamRemoteBrowserSettingsDescription,
			MarkdownDescription: PamRemoteBrowserSettingsMarkdownDescription,
			Attributes:          remoteBrowserRBISettingsDataSourceAttributes(),
		},
	}
}

func remoteBrowserRBISettingsDataSourceAttributes() map[string]dschema.Attribute {
	attrs := ConnectionDataSourceAttributes()
	attrs["workflow"] = pamrecords.PamWorkflowDataSourceAttribute()
	attrs["configuration"] = dschema.StringAttribute{
		Computed:            true,
		Description:         SettingsConfigurationDescription,
		MarkdownDescription: SettingsConfigurationMarkdownDescription,
	}
	return attrs
}

// ConnectionDataSourceAttributes returns the computed remote browser connection
// settings, mirroring ConnectionAttributes for data sources.
func ConnectionDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"remote_browser_isolation": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsRemoteBrowserIsolationDescription,
			MarkdownDescription: SettingsRemoteBrowserIsolationMarkdownDescription,
		},
		"connections_recording": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsConnectionsRecordingDescription,
			MarkdownDescription: SettingsConnectionsRecordingMarkdownDescription,
		},
		"key_events": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsKeyEventsDescription,
			MarkdownDescription: SettingsKeyEventsMarkdownDescription,
		},
		"allow_url_navigation": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsAllowURLNavigationDescription,
			MarkdownDescription: SettingsAllowURLNavigationMarkdownDescription,
		},
		"ignore_server_cert": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsIgnoreServerCertDescription,
			MarkdownDescription: SettingsIgnoreServerCertMarkdownDescription,
		},
		"allowed_urls": dschema.SetAttribute{
			Computed:            true,
			ElementType:         types.StringType,
			Description:         SettingsAllowedURLsDescription,
			MarkdownDescription: SettingsAllowedURLsMarkdownDescription,
		},
		"allowed_resource_urls": dschema.SetAttribute{
			Computed:            true,
			ElementType:         types.StringType,
			Description:         SettingsAllowedResourceURLsDescription,
			MarkdownDescription: SettingsAllowedResourceURLsMarkdownDescription,
		},
		"auto_fill_targets": dschema.SetAttribute{
			Computed:            true,
			ElementType:         types.StringType,
			Description:         SettingsAutoFillTargetsDescription,
			MarkdownDescription: SettingsAutoFillTargetsMarkdownDescription,
		},
		"auto_fill_credentials": dschema.StringAttribute{
			Computed:            true,
			Description:         SettingsAutoFillCredentialsDescription,
			MarkdownDescription: SettingsAutoFillCredentialsMarkdownDescription,
		},
		"allow_copy": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsAllowCopyDescription,
			MarkdownDescription: SettingsAllowCopyMarkdownDescription,
		},
		"allow_paste": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsAllowPasteDescription,
			MarkdownDescription: SettingsAllowPasteMarkdownDescription,
		},
		"clipboard_data_size_limit": dschema.StringAttribute{
			Computed:            true,
			Description:         pamrecords.ConnectionClipboardDataSizeLimitDescription,
			MarkdownDescription: pamrecords.ConnectionClipboardDataSizeLimitMarkdownDescription,
		},
		"disable_audio": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsDisableAudioDescription,
			MarkdownDescription: SettingsDisableAudioMarkdownDescription,
		},
		"audio_channels": dschema.Int32Attribute{
			Computed:            true,
			Description:         SettingsAudioChannelsDescription,
			MarkdownDescription: SettingsAudioChannelsMarkdownDescription,
		},
		"audio_bit_depth": dschema.Int64Attribute{
			Computed:            true,
			Description:         SettingsAudioBitDepthDescription,
			MarkdownDescription: SettingsAudioBitDepthMarkdownDescription,
		},
		"audio_sample_rate": dschema.Int64Attribute{
			Computed:            true,
			Description:         SettingsAudioSampleRateDescription,
			MarkdownDescription: SettingsAudioSampleRateMarkdownDescription,
		},
		"session_persistence": dschema.StringAttribute{
			Computed:            true,
			Description:         SettingsSessionPersistenceDescription,
			MarkdownDescription: SettingsSessionPersistenceMarkdownDescription,
		},
		"allow_file_uploads": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsAllowFileUploadsDescription,
			MarkdownDescription: SettingsAllowFileUploadsMarkdownDescription,
		},
		"allow_file_downloads": dschema.BoolAttribute{
			Computed:            true,
			Description:         SettingsAllowFileDownloadsDescription,
			MarkdownDescription: SettingsAllowFileDownloadsMarkdownDescription,
		},
		"allow_supply_user": dschema.BoolAttribute{
			Computed:            true,
			Description:         pamrecords.ConnectionAllowSupplyUserDescription,
			MarkdownDescription: pamrecords.ConnectionAllowSupplyUserMarkdownDescription,
		},
	}
}
