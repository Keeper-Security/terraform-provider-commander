// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamcloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/classic_share"
	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	commonpamcloud "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam/pam_cloud"
	commonrecordsutils "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/utils"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func (d *PamCloudDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data PamCloudDataSourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := d.EnsureApiManager(); err != nil {
		resp.Diagnostics.AddError(utils.ERR_MSG_PROVIDER_CONFIGURATION_ERROR, err.Error())
		return
	}

	recordUID := strings.TrimSpace(data.PamCloud.ValueString())
	if recordUID == "" {
		resp.Diagnostics.AddError(errSummaryReadPamCloudDataSource, "pam_cloud is empty")
		return
	}

	if err := utils.SyncDown(ctx, d.ApiManager); err != nil {
		resp.Diagnostics.AddError(utils.ErrSummarySyncDownFailed, err.Error())
		return
	}

	apiResp, err := commonrecordsutils.FetchVaultRecord(ctx, d.ApiManager, recordUID)
	if err != nil {
		resp.Diagnostics.AddError(errSummaryReadPamCloudDataSource, err.Error())
		return
	}

	if apiResp == nil || apiResp.Data == nil {
		resp.Diagnostics.AddError(errSummaryReadPamCloudDataSource, fmt.Sprintf("record %q not found or empty response", recordUID))
		return
	}

	var rec utils.VaultRecordGetResponse
	if err := utils.UnmarshalApiResponse(apiResp.Data, &rec); err != nil {
		resp.Diagnostics.AddError(errSummaryReadPamCloudDataSource, err.Error())
		return
	}

	if rec.Type != "" && rec.Type != utils.RecordTypePamCloud {
		resp.Diagnostics.AddError(
			errSummaryReadPamCloudDataSource,
			fmt.Sprintf("vault record type is %q, expected %q", rec.Type, utils.RecordTypePamCloud),
		)
		return
	}

	var state commonpamcloud.PamCloudResourceModel
	resp.Diagnostics.Append(commonpamcloud.MapVaultRecordGetResponseToPamCloudModel(&rec, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.PamCloud = types.StringValue(recordUID)
	data.Id = state.Id
	data.Title = state.Title
	data.Notes = state.Notes
	data.FolderLocation = state.FolderLocation
	data.URL = state.URL
	data.AccountIdentifier = state.AccountIdentifier
	data.PamSettings = commonpamcloud.PamSettingsFromRecord(ctx, &rec)

	// JIT, KeeperAI and workflow settings are not on the record; read them with `--show` and `pam workflow read`.
	// The configuration cannot be read for a cloud record, so Commander resolves it.
	jit, err := commonpamrecords.ReadJitSettings(ctx, d.ApiManager, recordUID, "")
	if err != nil {
		// A record without a PAM configuration link has no JIT settings to read.
		if !commonpamrecords.IsNotLinkedError(err) {
			resp.Diagnostics.AddWarning(utils.ErrSummaryReadPamJitSettingsFailed, err.Error())
		}
	} else if jit != nil {
		if data.PamSettings == nil {
			data.PamSettings = commonpamcloud.EmptyPamSettings()
		}
		data.PamSettings.Jit = jit
	}

	ai, err := commonpamrecords.ReadAiSettings(ctx, d.ApiManager, recordUID, "")
	if err != nil {
		if !commonpamrecords.IsNotLinkedError(err) {
			resp.Diagnostics.AddWarning(utils.ErrSummaryReadPamAiSettingsFailed, err.Error())
		}
	} else if ai != nil {
		if data.PamSettings == nil {
			data.PamSettings = commonpamcloud.EmptyPamSettings()
		}
		data.PamSettings.Ai = ai
	}

	// The workflow is stored by the Keeper router and needs no PAM configuration.
	workflow, err := commonpamrecords.ReadCloudWorkflow(ctx, d.ApiManager, recordUID)
	if err != nil {
		resp.Diagnostics.AddWarning(utils.ErrSummaryReadPamWorkflowFailed, err.Error())
	} else if workflow != nil {
		if data.PamSettings == nil {
			data.PamSettings = commonpamcloud.EmptyPamSettings()
		}
		data.PamSettings.Workflow = workflow
	}

	if err := classic_share.MapResponseToModel(rec.UserPermissions, &data.ShareModel); err != nil {
		resp.Diagnostics.AddError(errSummaryReadPamCloudDataSource, err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
