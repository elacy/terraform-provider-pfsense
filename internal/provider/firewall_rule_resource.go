package provider

import (
	"context"

	"github.com/elacy/terraform-provider-pfsense/v2/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// firewallRuleResource implements pfsense_firewall_rule.
//
// pfSense firewall rules have array-index object IDs that shift on reorder,
// plus a system-assigned immutable numeric `tracker`. When `tracker` is present
// in state it is used as the primary lookup key (allowing in-place description
// renames and safe migration of rules with empty or duplicate descriptions),
// falling back to `descr` when `tracker` is absent (such as on import by descr).
type firewallRuleResource struct {
	client *client.Client
}

var _ resource.Resource = (*firewallRuleResource)(nil)
var _ resource.ResourceWithConfigure = (*firewallRuleResource)(nil)
var _ resource.ResourceWithImportState = (*firewallRuleResource)(nil)

const (
	firewallRulePlural   = "/api/v2/firewall/rules"
	firewallRuleSingular = "/api/v2/firewall/rule"
)

type firewallRuleModel struct {
	ID              types.String `tfsdk:"id"`
	Tracker         types.String `tfsdk:"tracker"`
	Type            types.String `tfsdk:"type"`
	Interface       types.List   `tfsdk:"interface"`
	IPProtocol      types.String `tfsdk:"ipprotocol"`
	Protocol        types.String `tfsdk:"protocol"`
	ICMPType        types.List   `tfsdk:"icmptype"`
	Source          types.String `tfsdk:"source"`
	SourcePort      types.String `tfsdk:"source_port"`
	Destination     types.String `tfsdk:"destination"`
	DestinationPort types.String `tfsdk:"destination_port"`
	Descr           types.String `tfsdk:"descr"`
	Disabled        types.Bool   `tfsdk:"disabled"`
	Log             types.Bool   `tfsdk:"log"`
	Dscp            types.String `tfsdk:"dscp"`
	Tag             types.String `tfsdk:"tag"`
	StateType       types.String `tfsdk:"statetype"`
	TCPFlagsAny     types.Bool   `tfsdk:"tcp_flags_any"`
	TCPFlagsOutOf   types.List   `tfsdk:"tcp_flags_out_of"`
	TCPFlagsSet     types.List   `tfsdk:"tcp_flags_set"`
	Gateway         types.String `tfsdk:"gateway"`
	Sched           types.String `tfsdk:"sched"`
	DnPipe          types.String `tfsdk:"dnpipe"`
	PdPipe          types.String `tfsdk:"pdnpipe"`
	DefaultQueue    types.String `tfsdk:"defaultqueue"`
	AckQueue        types.String `tfsdk:"ackqueue"`
	Floating        types.Bool   `tfsdk:"floating"`
	Quick           types.Bool   `tfsdk:"quick"`
	Direction       types.String `tfsdk:"direction"`
}

func NewFirewallRuleResource() resource.Resource {
	return &firewallRuleResource{}
}

func (r *firewallRuleResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "pfsense_firewall_rule"
}

func (r *firewallRuleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = resourceClient(ctx, req, resp)
}

func (r *firewallRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version:     1,
		Description: "Manages a firewall rule. Rules are identified by a unique `descr` value.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The rule description (or tracker ID during state migration before a description is assigned).",
			},
			"tracker": constantComputedStringAttribute("The pfSense-assigned unique numeric tracker ID for this rule. Used as the primary lookup key when present so rules can be updated or renamed in place."),
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The rule action: pass, block or reject.",
				Validators:  []validator.String{stringvalidator.OneOf("pass", "block", "reject")},
			},
			"interface": requiredStringListAttribute("The interface(s) this rule applies to (e.g. `lan`, `wan`)."),
			"ipprotocol": schema.StringAttribute{
				Required:    true,
				Description: "The address family: inet or inet6.",
				Validators:  []validator.String{stringvalidator.OneOf("inet", "inet6")},
			},
			"protocol": optionalStringAttribute("The protocol this rule matches (tcp, udp, icmp, ...).", stringvalidator.OneOf(firewallRuleProtocols...)),
			"icmptype": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "ICMP types this rule matches (when protocol is icmp).",
			},
			"source": schema.StringAttribute{
				Required:    true,
				Description: "Source address: IP, subnet CIDR, alias name, interface, `any`, `(self)`, or negated with `!`.",
			},
			"source_port": optionalStringAttribute("Source port or range (`port` or `start:end`), or port alias.", isPortOrRange()),
			"destination": schema.StringAttribute{
				Required:    true,
				Description: "Destination address: IP, subnet CIDR, alias name, interface, `any`, `(self)`, or negated with `!`.",
			},
			"destination_port": optionalStringAttribute("Destination port or range (`port` or `start:end`), or port alias.", isPortOrRange()),
			"descr": schema.StringAttribute{
				Required:    true,
				Description: "Description for the rule. Unique descriptions are recommended; when a pfSense `tracker` ID is present in state, updates and renames happen in place.",
			},
			"disabled": schema.BoolAttribute{
				Optional:    true,
				Description: "Create the rule disabled.",
			},
			"log": schema.BoolAttribute{
				Optional:    true,
				Description: "Log packets that match this rule.",
			},
			"dscp": schema.StringAttribute{
				Optional:    true,
				Description: "Differentiated Services Code Point value.",
			},
			"tag": schema.StringAttribute{
				Optional:    true,
				Description: "Packet filter tag for this rule.",
			},
			"statetype": schema.StringAttribute{
				Optional:    true,
				Description: "State tracking behaviour (default `keep state`).",
			},
			"tcp_flags_any": schema.BoolAttribute{
				Optional:    true,
				Description: "Match any of the specified TCP flags.",
			},
			"tcp_flags_out_of": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "TCP flags to match out of.",
			},
			"tcp_flags_set": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "TCP flags that must be set.",
			},
			"gateway": schema.StringAttribute{
				Optional:    true,
				Description: "Gateway name to route matching traffic through.",
			},
			"sched": schema.StringAttribute{
				Optional:    true,
				Description: "Firewall schedule name that gates this rule.",
			},
			"dnpipe": schema.StringAttribute{
				Optional:    true,
				Description: "Download limiter/queue name.",
			},
			"pdnpipe": schema.StringAttribute{
				Optional:    true,
				Description: "Upload limiter/queue name.",
			},
			"defaultqueue": schema.StringAttribute{
				Optional:    true,
				Description: "Default queue name for the limiter.",
			},
			"ackqueue": schema.StringAttribute{
				Optional:    true,
				Description: "ACK queue name for the limiter.",
			},
			"floating": schema.BoolAttribute{
				Optional:    true,
				Description: "Create a floating rule. Changing the effective value replaces the rule.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = req.StateValue.ValueBool() != req.PlanValue.ValueBool()
					}, "Changing floating mode requires replacement.", "Changing floating mode requires replacement."),
				},
			},
			"quick": schema.BoolAttribute{
				Optional:    true,
				Description: "Apply the rule immediately and stop processing subsequent rules on match.",
			},
			"direction": schema.StringAttribute{
				Optional:    true,
				Description: "Match direction: any, in or out (default `any`).",
				Validators:  []validator.String{stringvalidator.OneOf("any", "in", "out")},
			},
		},
	}
}

func (r *firewallRuleResource) payload(plan firewallRuleModel) map[string]any {
	p := map[string]any{}
	setString(p, "type", plan.Type)
	setStringList(p, "interface", plan.Interface)
	setString(p, "ipprotocol", plan.IPProtocol)
	setString(p, "protocol", plan.Protocol)
	setStringList(p, "icmptype", plan.ICMPType)
	setString(p, "source", plan.Source)
	setString(p, "source_port", plan.SourcePort)
	setString(p, "destination", plan.Destination)
	setString(p, "destination_port", plan.DestinationPort)
	setString(p, "descr", plan.Descr)
	setBool(p, "disabled", plan.Disabled)
	setBool(p, "log", plan.Log)
	setString(p, "dscp", plan.Dscp)
	setString(p, "tag", plan.Tag)
	setString(p, "statetype", plan.StateType)
	setBool(p, "tcp_flags_any", plan.TCPFlagsAny)
	setStringList(p, "tcp_flags_out_of", plan.TCPFlagsOutOf)
	setStringList(p, "tcp_flags_set", plan.TCPFlagsSet)
	setString(p, "gateway", plan.Gateway)
	setString(p, "sched", plan.Sched)
	setString(p, "dnpipe", plan.DnPipe)
	setString(p, "pdnpipe", plan.PdPipe)
	setString(p, "defaultqueue", plan.DefaultQueue)
	setString(p, "ackqueue", plan.AckQueue)
	setBool(p, "quick", plan.Quick)
	setString(p, "direction", plan.Direction)
	return p
}

// isNumericID reports whether s is a non-empty string of ASCII digits,
// matching pfSense firewall rule tracker IDs (e.g. "1760294442").
func isNumericID(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// findRule locates a firewall rule by its immutable pfSense tracker when
// available, falling back to descr (or numeric ID lookup on import).
func (r *firewallRuleResource) findRule(ctx context.Context, tracker, descr, idAttr string) (any, map[string]any, bool, error) {
	if tracker != "" {
		return findByKey(ctx, r.client, firewallRulePlural, "tracker", tracker)
	}
	if descr != "" {
		return findByKey(ctx, r.client, firewallRulePlural, "descr", descr)
	}
	if isNumericID(idAttr) {
		return findByKey(ctx, r.client, firewallRulePlural, "tracker", idAttr)
	}
	if idAttr != "" {
		return findByKey(ctx, r.client, firewallRulePlural, "descr", idAttr)
	}
	return nil, nil, false, nil
}

func (r *firewallRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan firewallRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}

	unlock, err := r.client.LockEndpoint(ctx, firewallRuleSingular)
	if err != nil {
		resp.Diagnostics.AddError("failed to create firewall rule", err.Error())
		return
	}
	defer unlock()

	payload := r.payload(plan)
	// pfSense only accepts the floating flag on creation.
	setBool(payload, "floating", plan.Floating)
	applyNow(payload)
	raw, err := r.client.Create(ctx, firewallRuleSingular, payload)
	if err != nil {
		resp.Diagnostics.AddError("failed to create firewall rule", err.Error())
		return
	}
	obj, err := decodeObject(raw)
	if err != nil {
		resp.Diagnostics.AddError("failed to create firewall rule", err.Error())
		return
	}
	plan.Tracker = strValue(getString(obj, "tracker"))
	plan.ID = plan.Descr
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *firewallRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state firewallRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}

	_, obj, found, err := r.findRule(ctx, state.Tracker.ValueString(), state.Descr.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to read firewall rule", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	tracker := getString(obj, "tracker")
	descr := getString(obj, "descr")
	state.Tracker = strValue(tracker)
	state.Descr = strValue(descr)
	if descr != nil && *descr != "" {
		state.ID = types.StringValue(*descr)
	} else if tracker != nil && *tracker != "" {
		state.ID = types.StringValue(*tracker)
	}
	state.Type = strValue(getString(obj, "type"))
	state.Interface = strListValue(ctx, getStringSlice(obj, "interface"))
	state.IPProtocol = strValue(getString(obj, "ipprotocol"))
	state.Protocol = strValuePreservingNull(state.Protocol, getString(obj, "protocol"))
	state.ICMPType = strListValuePreservingNull(ctx, state.ICMPType, getStringSlice(obj, "icmptype"))
	state.Source = strValue(getString(obj, "source"))
	state.SourcePort = strValuePreservingNull(state.SourcePort, getString(obj, "source_port"))
	state.Destination = strValue(getString(obj, "destination"))
	state.DestinationPort = strValuePreservingNull(state.DestinationPort, getString(obj, "destination_port"))
	state.Disabled = boolValuePreservingNullDefault(state.Disabled, getBool(obj, "disabled"), false)
	state.Log = boolValuePreservingNullDefault(state.Log, getBool(obj, "log"), false)
	state.Dscp = strValuePreservingNull(state.Dscp, getString(obj, "dscp"))
	state.Tag = strValuePreservingNull(state.Tag, getString(obj, "tag"))
	state.StateType = strValuePreservingNullDefault(state.StateType, getString(obj, "statetype"), "keep state")
	state.TCPFlagsAny = boolValuePreservingNullDefault(state.TCPFlagsAny, getBool(obj, "tcp_flags_any"), false)
	state.TCPFlagsOutOf = strListValuePreservingNull(ctx, state.TCPFlagsOutOf, getStringSlice(obj, "tcp_flags_out_of"))
	state.TCPFlagsSet = strListValuePreservingNull(ctx, state.TCPFlagsSet, getStringSlice(obj, "tcp_flags_set"))
	state.Gateway = strValuePreservingNull(state.Gateway, getString(obj, "gateway"))
	state.Sched = strValuePreservingNull(state.Sched, getString(obj, "sched"))
	state.DnPipe = strValuePreservingNull(state.DnPipe, getString(obj, "dnpipe"))
	state.PdPipe = strValuePreservingNull(state.PdPipe, getString(obj, "pdnpipe"))
	state.DefaultQueue = strValuePreservingNull(state.DefaultQueue, getString(obj, "defaultqueue"))
	state.AckQueue = strValuePreservingNull(state.AckQueue, getString(obj, "ackqueue"))
	// The API can omit false. Preserve an explicitly configured false on refresh.
	floating := getBool(obj, "floating")
	if floating == nil {
		floating = new(bool)
	}
	state.Floating = boolValuePreservingNullDefault(state.Floating, floating, false)
	state.Quick = boolValuePreservingNullDefault(state.Quick, getBool(obj, "quick"), false)
	state.Direction = strValuePreservingNullDefault(state.Direction, getString(obj, "direction"), "any")
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *firewallRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state firewallRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}

	unlock, err := r.client.LockEndpoint(ctx, firewallRuleSingular)
	if err != nil {
		resp.Diagnostics.AddError("failed to update firewall rule", err.Error())
		return
	}
	defer unlock()

	id, _, found, err := r.findRule(ctx, state.Tracker.ValueString(), state.Descr.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to update firewall rule", err.Error())
		return
	}
	if !found {
		label := state.Descr.ValueString()
		if label == "" {
			label = state.Tracker.ValueString()
		}
		if label == "" {
			label = state.ID.ValueString()
		}
		resp.Diagnostics.AddError("firewall rule not found", "rule "+label+" no longer exists")
		return
	}

	payload := r.payload(plan)
	payload["id"] = id
	applyNow(payload)

	raw, err := r.client.Update(ctx, firewallRuleSingular, payload)
	if err != nil {
		resp.Diagnostics.AddError("failed to update firewall rule", err.Error())
		return
	}
	obj, err := decodeObject(raw)
	if err != nil {
		resp.Diagnostics.AddError("failed to update firewall rule", err.Error())
		return
	}
	if plan.Tracker.IsUnknown() {
		plan.Tracker = strValue(getString(obj, "tracker"))
	}
	if plan.Descr.ValueString() != "" {
		plan.ID = plan.Descr
	} else if !plan.Tracker.IsNull() && !plan.Tracker.IsUnknown() {
		plan.ID = plan.Tracker
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *firewallRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state firewallRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}

	unlock, err := r.client.LockEndpoint(ctx, firewallRuleSingular)
	if err != nil {
		resp.Diagnostics.AddError("failed to delete firewall rule", err.Error())
		return
	}
	defer unlock()

	id, _, found, err := r.findRule(ctx, state.Tracker.ValueString(), state.Descr.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to delete firewall rule", err.Error())
		return
	}
	if !found {
		return
	}

	q := client.Query{}.Set("id", formatID(id)).Set("apply", "true")
	if err := r.client.Delete(ctx, firewallRuleSingular, q); err != nil {
		resp.Diagnostics.AddError("failed to delete firewall rule", err.Error())
	}
}

func (r *firewallRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
