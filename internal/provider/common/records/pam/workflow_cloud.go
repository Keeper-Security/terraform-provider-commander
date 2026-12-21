// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords

import (
	"context"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// PamCloudWorkflowModel maps the workflow block of PAM Cloud records. It is
// PamWorkflowModel without start_access_on_approval, which PAM Cloud records do
// not offer. The workflow is created and updated with start_access_on_approval
// left at its default (false).
type PamCloudWorkflowModel struct {
	CheckoutNeeded  types.Bool                       `tfsdk:"checkout_needed"`
	RequireMfa      types.Bool                       `tfsdk:"require_mfa"`
	AccessDuration  types.String                     `tfsdk:"access_duration"`
	AllowedDays     types.Set                        `tfsdk:"allowed_days"`
	TimeRange       types.String                     `tfsdk:"time_range"`
	Timezone        types.String                     `tfsdk:"timezone"`
	RequestApproval *PamWorkflowRequestApprovalModel `tfsdk:"request_approval"`
}

// toWorkflow converts the cloud model to the shared workflow model.
func (m *PamCloudWorkflowModel) toWorkflow() *PamWorkflowModel {
	if m == nil {
		return nil
	}
	return &PamWorkflowModel{
		CheckoutNeeded:        m.CheckoutNeeded,
		StartAccessOnApproval: types.BoolValue(false),
		RequireMfa:            m.RequireMfa,
		AccessDuration:        m.AccessDuration,
		AllowedDays:           m.AllowedDays,
		TimeRange:             m.TimeRange,
		Timezone:              m.Timezone,
		RequestApproval:       m.RequestApproval,
	}
}

func cloudWorkflowFrom(w *PamWorkflowModel) *PamCloudWorkflowModel {
	if w == nil {
		return nil
	}
	return &PamCloudWorkflowModel{
		CheckoutNeeded:  w.CheckoutNeeded,
		RequireMfa:      w.RequireMfa,
		AccessDuration:  w.AccessDuration,
		AllowedDays:     w.AllowedDays,
		TimeRange:       w.TimeRange,
		Timezone:        w.Timezone,
		RequestApproval: w.RequestApproval,
	}
}

// PamCloudSettingsWorkflowBlock returns the pam_settings.workflow block of PAM
// Cloud records: the common workflow block without start_access_on_approval.
func PamCloudSettingsWorkflowBlock() schema.SingleNestedBlock {
	block := CommonPamSettingsWorkflowBlock()
	attrs := workflowResourceAttributes()
	delete(attrs, "start_access_on_approval")
	block.Attributes = attrs
	return block
}

// PamCloudWorkflowDataSourceAttribute returns the computed workflow attribute
// of PAM Cloud data sources, without start_access_on_approval.
func PamCloudWorkflowDataSourceAttribute() dschema.SingleNestedAttribute {
	attribute := PamWorkflowDataSourceAttribute()
	attrs := make(map[string]dschema.Attribute, len(attribute.Attributes))
	for name, a := range attribute.Attributes {
		if name != "start_access_on_approval" {
			attrs[name] = a
		}
	}
	attribute.Attributes = attrs
	return attribute
}

// ApplyCloudWorkflow is ApplyWorkflow for PAM Cloud records. On success it
// updates *plan in place with the values Commander stored.
func ApplyCloudWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string, plan, state *PamCloudWorkflowModel) error {
	full := plan.toWorkflow()
	if err := ApplyWorkflow(ctx, apiManager, recordUID, full, state.toWorkflow()); err != nil {
		return err
	}
	if plan != nil && full != nil {
		*plan = *cloudWorkflowFrom(full)
	}
	return nil
}

// RefreshCloudWorkflow is RefreshWorkflow for PAM Cloud records.
func RefreshCloudWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string, existing *PamCloudWorkflowModel) (*PamCloudWorkflowModel, error) {
	refreshed, err := RefreshWorkflow(ctx, apiManager, recordUID, existing.toWorkflow())
	if err != nil {
		return existing, err
	}
	return cloudWorkflowFrom(refreshed), nil
}

// ReadCloudWorkflow is ReadWorkflow for PAM Cloud records.
func ReadCloudWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string) (*PamCloudWorkflowModel, error) {
	workflow, err := ReadWorkflow(ctx, apiManager, recordUID)
	if err != nil {
		return nil, err
	}
	return cloudWorkflowFrom(workflow), nil
}
