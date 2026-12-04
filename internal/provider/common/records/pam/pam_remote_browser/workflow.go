// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamremotebrowser

import (
	"context"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	pamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
)

// PamRemoteBrowserWorkflow returns the workflow of the settings, or nil.
func PamRemoteBrowserWorkflow(settings *PamRemoteBrowserSettingsModel) *pamrecords.PamWorkflowModel {
	if settings == nil {
		return nil
	}
	return settings.Workflow
}

// ApplyPamRemoteBrowserWorkflow applies pam_remote_browser_settings.workflow,
// moving the record's workflow from state to plan. It updates the plan's
// workflow in place with the values Commander stored.
func ApplyPamRemoteBrowserWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string, plan, state *PamRemoteBrowserSettingsModel) error {
	return pamrecords.ApplyWorkflow(ctx, apiManager, recordUID, PamRemoteBrowserWorkflow(plan), PamRemoteBrowserWorkflow(state))
}
