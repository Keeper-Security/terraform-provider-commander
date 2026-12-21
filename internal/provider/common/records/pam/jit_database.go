// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords

import (
	"context"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Keeper Vault does not offer ephemeral_account_type, and so not
// pam_directory_record (which only applies to domain accounts), for PAM
// Database records. The database jit block is the common jit block without
// them; the shared JIT logic runs on the common model through the converters
// below, with both left null.

// databaseJitBlock returns the pam_settings.jit block of PAM Database records.
func databaseJitBlock() schema.SingleNestedBlock {
	attrs := CommonPamSettingsJitSchema()
	delete(attrs, "ephemeral_account_type")
	delete(attrs, "pam_directory_record")
	return schema.SingleNestedBlock{
		Description:         PamSettingsJitDescription,
		MarkdownDescription: PamSettingsJitMarkdownDescription,
		Attributes:          attrs,
		Validators:          []validator.Object{JitElevationExpiryValidator()},
	}
}

// databaseJitDataSourceAttribute returns the computed jit attribute of PAM
// Database data sources.
func databaseJitDataSourceAttribute() dschema.SingleNestedAttribute {
	attribute := PamSettingsJitDataSourceAttribute()
	attrs := make(map[string]dschema.Attribute, len(attribute.Attributes))
	for name, a := range attribute.Attributes {
		if name != "ephemeral_account_type" && name != "pam_directory_record" {
			attrs[name] = a
		}
	}
	attribute.Attributes = attrs
	return attribute
}

func databaseJitToCommon(j *DatabaseJitResourceModel) *CommonPamSettingsJitResourceModel {
	if j == nil {
		return nil
	}
	return &CommonPamSettingsJitResourceModel{
		CreateEphemeral:       j.CreateEphemeral,
		Elevate:               j.Elevate,
		ElevationMethod:       j.ElevationMethod,
		ElevationString:       j.ElevationString,
		ElevationExpiry:       j.ElevationExpiry,
		BaseDistinguishedName: j.BaseDistinguishedName,
		EphemeralAccountType:  types.StringNull(),
		PamDirectoryRecord:    types.StringNull(),
	}
}

func commonJitToDatabase(j *CommonPamSettingsJitResourceModel) *DatabaseJitResourceModel {
	if j == nil {
		return nil
	}
	return &DatabaseJitResourceModel{
		CreateEphemeral:       j.CreateEphemeral,
		Elevate:               j.Elevate,
		ElevationMethod:       j.ElevationMethod,
		ElevationString:       j.ElevationString,
		ElevationExpiry:       j.ElevationExpiry,
		BaseDistinguishedName: j.BaseDistinguishedName,
	}
}

func databaseSettingsCommonToCommon(m databasePamSettingsCommonModel) pamSettingsCommonModel {
	return pamSettingsCommonModel{
		AllowSupplyHost:           m.AllowSupplyHost,
		Tunnel:                    m.Tunnel,
		Configuration:             m.Configuration,
		AdministrativeCredentials: m.AdministrativeCredentials,
		Jit:                       databaseJitToCommon(m.Jit),
		Ai:                        m.Ai,
		Workflow:                  m.Workflow,
	}
}

func commonSettingsCommonToDatabase(m pamSettingsCommonModel) databasePamSettingsCommonModel {
	return databasePamSettingsCommonModel{
		AllowSupplyHost:           m.AllowSupplyHost,
		Tunnel:                    m.Tunnel,
		Configuration:             m.Configuration,
		AdministrativeCredentials: m.AdministrativeCredentials,
		Jit:                       commonJitToDatabase(m.Jit),
		Ai:                        m.Ai,
		Workflow:                  m.Workflow,
	}
}

// RefreshDatabaseJitSettings is RefreshJitSettings for PAM Database records.
func RefreshDatabaseJitSettings(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration types.String, existing *DatabaseJitResourceModel) (*DatabaseJitResourceModel, error) {
	refreshed, err := RefreshJitSettings(ctx, apiManager, recordUID, configuration, databaseJitToCommon(existing))
	if err != nil {
		return existing, err
	}
	return commonJitToDatabase(refreshed), nil
}

// ReadDatabaseJitSettings is ReadJitSettings for PAM Database records.
func ReadDatabaseJitSettings(ctx context.Context, apiManager *api.ApiManager, recordUID, configuration string) (*DatabaseJitResourceModel, error) {
	jit, err := ReadJitSettings(ctx, apiManager, recordUID, configuration)
	if err != nil {
		return nil, err
	}
	return commonJitToDatabase(jit), nil
}
