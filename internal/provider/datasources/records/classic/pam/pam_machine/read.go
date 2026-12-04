// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pammachine

import (
	"context"
	"fmt"
	"strings"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/classic_share"
	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	commonpammachine "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam/pam_machine"
	commonrecordsutils "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/utils"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func (d *PamMachineDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data PamMachineDataSourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := d.EnsureApiManager(); err != nil {
		resp.Diagnostics.AddError(utils.ERR_MSG_PROVIDER_CONFIGURATION_ERROR, err.Error())
		return
	}

	recordUID := strings.TrimSpace(data.PamMachine.ValueString())
	if recordUID == "" {
		resp.Diagnostics.AddError(errSummaryReadPamMachineDataSource, "pam_machine is empty")
		return
	}

	if err := utils.SyncDown(ctx, d.ApiManager); err != nil {
		resp.Diagnostics.AddError(utils.ErrSummarySyncDownFailed, err.Error())
		return
	}

	apiResp, err := commonrecordsutils.FetchVaultRecord(ctx, d.ApiManager, recordUID)
	if err != nil {
		resp.Diagnostics.AddError(errSummaryReadPamMachineDataSource, err.Error())
		return
	}

	if apiResp == nil || apiResp.Data == nil {
		resp.Diagnostics.AddError(errSummaryReadPamMachineDataSource, fmt.Sprintf("record %q not found or empty response", recordUID))
		return
	}

	var rec utils.VaultRecordGetResponse
	if err := utils.UnmarshalApiResponse(apiResp.Data, &rec); err != nil {
		resp.Diagnostics.AddError(errSummaryReadPamMachineDataSource, err.Error())
		return
	}

	if rec.Type != "" && rec.Type != utils.RecordTypePamMachine {
		resp.Diagnostics.AddError(
			errSummaryReadPamMachineDataSource,
			fmt.Sprintf("vault record type is %q, expected %q", rec.Type, utils.RecordTypePamMachine),
		)
		return
	}

	var state commonpammachine.PamMachineResourceModel
	resp.Diagnostics.Append(commonpammachine.MapVaultRecordGetResponseToPamMachineModel(&rec, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// JIT and KeeperAI settings are not part of `get --include-dag`; read them separately.
	if state.PamSettings != nil && !state.PamSettings.Configuration.IsNull() && state.PamSettings.Configuration.ValueString() != "" {
		jit, err := commonpamrecords.ReadJitSettings(ctx, d.ApiManager, recordUID, state.PamSettings.Configuration.ValueString())
		if err != nil {
			resp.Diagnostics.AddWarning(utils.ErrSummaryReadPamJitSettingsFailed, err.Error())
		} else {
			state.PamSettings.Jit = jit
		}

		ai, err := commonpamrecords.ReadAiSettings(ctx, d.ApiManager, recordUID, state.PamSettings.Configuration.ValueString())
		if err != nil {
			resp.Diagnostics.AddWarning(utils.ErrSummaryReadPamAiSettingsFailed, err.Error())
		} else {
			state.PamSettings.Ai = ai
		}
	}

	// The workflow is stored by the Keeper router and does not need a PAM configuration.
	if state.PamSettings != nil {
		workflow, err := commonpamrecords.ReadWorkflow(ctx, d.ApiManager, recordUID)
		if err != nil {
			resp.Diagnostics.AddWarning(utils.ErrSummaryReadPamWorkflowFailed, err.Error())
		} else {
			state.PamSettings.Workflow = workflow
		}
	}

	data.PamMachine = types.StringValue(recordUID)
	data.Id = state.Id
	data.Title = state.Title
	data.Notes = state.Notes
	data.FolderLocation = state.FolderLocation
	data.HostnameOrIP = state.HostnameOrIP
	data.OperatingSystem = state.OperatingSystem
	data.InstanceName = state.InstanceName
	data.InstanceId = state.InstanceId
	data.ProviderGroup = state.ProviderGroup
	data.ProviderRegion = state.ProviderRegion
	data.PamSettings = state.PamSettings

	if err := classic_share.MapResponseToModel(rec.UserPermissions, &data.ShareModel); err != nil {
		resp.Diagnostics.AddError(errSummaryReadPamMachineDataSource, err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
