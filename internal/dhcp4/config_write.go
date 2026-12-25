package dhcp4

import (
	"context"
	"encoding/json"
	stderrors "errors"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/wfdewith/terraform-provider-kea/kea/keadhcp4"
)

// private state key
const unsavedKey = "unsaved_change"

const (
	unsavedUpdate = "update"
	unsavedDelete = "delete"
)

const retryDetail = " The next apply writes the configuration again."

type privateStateReader interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

// applied reports whether Kea applied the change, even when it could not
// write it to disk.
func applied(err error) bool {
	var writeErr *keadhcp4.ConfigWriteError
	return err == nil || stderrors.As(err, &writeErr)
}

// A warning, since an error taints the resource.
func addCreateWriteError(ctx context.Context, diags *diag.Diagnostics, private privateState, err error) {
	if err != nil {
		diags.Append(setUnsaved(ctx, private, unsavedUpdate)...)
		diags.AddWarning("Error Writing Configuration", err.Error()+"."+retryDetail)
	}
}

func addUpdateWriteError(ctx context.Context, diags *diag.Diagnostics, private privateState, err error) {
	if err == nil {
		diags.Append(private.SetKey(ctx, unsavedKey, nil)...)
		return
	}
	diags.Append(setUnsaved(ctx, private, unsavedUpdate)...)
	diags.AddError("Error Writing Configuration", err.Error()+"."+retryDetail)
}

// An error, so that the state keeps the object.
func addDeleteError(ctx context.Context, diags *diag.Diagnostics, private privateState, summary string, err error) {
	if applied(err) {
		diags.Append(setUnsaved(ctx, private, unsavedDelete)...)
		diags.AddError("Error Writing Configuration", err.Error()+"."+retryDetail)
		return
	}
	diags.AddError(summary, err.Error())
}

// readMissing keeps an unsaved delete in state.
func readMissing(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	unsaved, diags := getUnsaved(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if unsaved != unsavedDelete {
		resp.State.RemoveResource(ctx)
	}
}

func readFound(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	unsaved, diags := getUnsaved(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if unsaved == unsavedDelete {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, unsavedKey, nil)...)
	}
}

// planUnsaved forces a change by making computed unknown.
func planUnsaved(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, computed path.Path) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	unsaved, diags := getUnsaved(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if unsaved == "" {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, computed, types.StringUnknown())...)
	if unsaved == unsavedDelete {
		resp.RequiresReplace = append(resp.RequiresReplace, computed)
	}
	resp.Diagnostics.AddWarning("Unsaved Configuration",
		"Kea applied the last change to this resource but could not write it to its configuration file. Applying this plan writes it again.")
}

func setUnsaved(ctx context.Context, private privateState, change string) diag.Diagnostics {
	value, err := json.Marshal(change)
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Error Saving Private State", err.Error())
		return diags
	}
	return private.SetKey(ctx, unsavedKey, value)
}

func getUnsaved(ctx context.Context, private privateStateReader) (string, diag.Diagnostics) {
	value, diags := private.GetKey(ctx, unsavedKey)
	if value == nil {
		return "", diags
	}
	var change string
	if err := json.Unmarshal(value, &change); err != nil {
		diags.AddError("Error Reading Private State", err.Error())
	}
	return change, diags
}
