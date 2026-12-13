package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/elacy/terraform-provider-pfsense/v2/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ---------------------------------------------------------------------------
// pfsense_firewall_aliases (data source)
// ---------------------------------------------------------------------------

type firewallAliasesDataSource struct{ client *client.Client }

var _ datasource.DataSource = (*firewallAliasesDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*firewallAliasesDataSource)(nil)

type firewallAliasesDataSourceModel struct {
	Name    types.String            `tfsdk:"name"`
	Aliases []firewallAliasListItem `tfsdk:"aliases"`
}

// firewallAliasListItem is the data-source representation of an alias (a subset
// of the resource model).
type firewallAliasListItem struct {
	Name    types.String `tfsdk:"name"`
	Type    types.String `tfsdk:"type"`
	Descr   types.String `tfsdk:"descr"`
	Address types.List   `tfsdk:"address"`
}

func NewFirewallAliasesDataSource() datasource.DataSource { return &firewallAliasesDataSource{} }

func (d *firewallAliasesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "pfsense_firewall_aliases"
}
func (d *firewallAliasesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataSourceClient(ctx, req, resp)
}
func (d *firewallAliasesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists firewall aliases.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{Optional: true, Description: "Filter aliases by name (exact match)."},
			"aliases": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":    schema.StringAttribute{Computed: true},
						"type":    schema.StringAttribute{Computed: true},
						"descr":   schema.StringAttribute{Computed: true},
						"address": schema.ListAttribute{Computed: true, ElementType: types.StringType},
					},
				},
			},
		},
	}
}

func (d *firewallAliasesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config firewallAliasesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	var q client.Query
	if !config.Name.IsNull() && config.Name.ValueString() != "" {
		q = client.Query{}.Set("name__exact", config.Name.ValueString())
	}
	items, err := d.client.List(ctx, firewallAliasPlural, q)
	if err != nil {
		resp.Diagnostics.AddError("failed to list aliases", err.Error())
		return
	}
	aliases := make([]firewallAliasListItem, 0, len(items))
	for _, item := range items {
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		aliases = append(aliases, firewallAliasListItem{
			Name:    strValue(getString(obj, "name")),
			Type:    strValue(getString(obj, "type")),
			Descr:   strValue(getString(obj, "descr")),
			Address: strListValue(ctx, getStringSlice(obj, "address")),
		})
	}
	config.Aliases = aliases
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// pfsense_interfaces (data source)
// ---------------------------------------------------------------------------

type interfacesDataSource struct{ client *client.Client }

var _ datasource.DataSource = (*interfacesDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*interfacesDataSource)(nil)

type interfaceItem struct {
	ID     types.String `tfsdk:"id"`
	If     types.String `tfsdk:"if"`
	Descr  types.String `tfsdk:"descr"`
	Enable types.Bool   `tfsdk:"enable"`
	IPAddr types.String `tfsdk:"ipaddr"`
	Subnet types.Int64  `tfsdk:"subnet"`
}

type interfacesDataSourceModel struct {
	Interfaces []interfaceItem `tfsdk:"interfaces"`
}

func NewInterfacesDataSource() datasource.DataSource { return &interfacesDataSource{} }

func (d *interfacesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "pfsense_interfaces"
}
func (d *interfacesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataSourceClient(ctx, req, resp)
}
func (d *interfacesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists network interfaces.",
		Attributes: map[string]schema.Attribute{
			"interfaces": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":     schema.StringAttribute{Computed: true},
						"if":     schema.StringAttribute{Computed: true},
						"descr":  schema.StringAttribute{Computed: true},
						"enable": schema.BoolAttribute{Computed: true},
						"ipaddr": schema.StringAttribute{Computed: true},
						"subnet": schema.Int64Attribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *interfacesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config interfacesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	items, err := d.client.List(ctx, "/api/v2/interfaces", nil)
	if err != nil {
		resp.Diagnostics.AddError("failed to list interfaces", err.Error())
		return
	}
	out := make([]interfaceItem, 0, len(items))
	for _, item := range items {
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		out = append(out, interfaceItem{
			ID:     strValue(getString(obj, "id")),
			If:     strValue(getString(obj, "if")),
			Descr:  strValue(getString(obj, "descr")),
			Enable: boolValue(getBool(obj, "enable")),
			IPAddr: strValue(getString(obj, "ipaddr")),
			Subnet: intValue(getInt(obj, "subnet")),
		})
	}
	config.Interfaces = out
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// pfsense_routing_gateways (data source)
// ---------------------------------------------------------------------------

type routingGatewaysDataSource struct{ client *client.Client }

var _ datasource.DataSource = (*routingGatewaysDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*routingGatewaysDataSource)(nil)

type gatewayItem struct {
	Name      types.String `tfsdk:"name"`
	Gateway   types.String `tfsdk:"gateway"`
	Interface types.String `tfsdk:"interface"`
	Disabled  types.Bool   `tfsdk:"disabled"`
}

type routingGatewaysDataSourceModel struct {
	Gateways []gatewayItem `tfsdk:"gateways"`
}

func NewRoutingGatewaysDataSource() datasource.DataSource { return &routingGatewaysDataSource{} }

func (d *routingGatewaysDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "pfsense_routing_gateways"
}
func (d *routingGatewaysDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataSourceClient(ctx, req, resp)
}
func (d *routingGatewaysDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists routing gateways.",
		Attributes: map[string]schema.Attribute{
			"gateways": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":      schema.StringAttribute{Computed: true},
						"gateway":   schema.StringAttribute{Computed: true},
						"interface": schema.StringAttribute{Computed: true},
						"disabled":  schema.BoolAttribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *routingGatewaysDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config routingGatewaysDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	items, err := d.client.List(ctx, routingGatewayPlural, nil)
	if err != nil {
		resp.Diagnostics.AddError("failed to list gateways", err.Error())
		return
	}
	out := make([]gatewayItem, 0, len(items))
	for _, item := range items {
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		out = append(out, gatewayItem{
			Name:      strValue(getString(obj, "name")),
			Gateway:   strValue(getString(obj, "gateway")),
			Interface: strValue(getString(obj, "interface")),
			Disabled:  boolValue(getBool(obj, "disabled")),
		})
	}
	config.Gateways = out
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// pfsense_system_certificates (data source)
// ---------------------------------------------------------------------------

type systemCertificatesDataSource struct{ client *client.Client }

var _ datasource.DataSource = (*systemCertificatesDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*systemCertificatesDataSource)(nil)

type certificateItem struct {
	Descr      types.String `tfsdk:"descr"`
	RefID      types.String `tfsdk:"refid"`
	Caref      types.String `tfsdk:"caref"`
	Type       types.String `tfsdk:"type"`
	ValidUntil types.String `tfsdk:"valid_until"`
}

type systemCertificatesDataSourceModel struct {
	Certificates []certificateItem `tfsdk:"certificates"`
}

func NewSystemCertificatesDataSource() datasource.DataSource { return &systemCertificatesDataSource{} }

func (d *systemCertificatesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "pfsense_system_certificates"
}
func (d *systemCertificatesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataSourceClient(ctx, req, resp)
}
func (d *systemCertificatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists certificates.",
		Attributes: map[string]schema.Attribute{
			"certificates": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"descr":       schema.StringAttribute{Computed: true},
						"refid":       schema.StringAttribute{Computed: true},
						"caref":       schema.StringAttribute{Computed: true},
						"type":        schema.StringAttribute{Computed: true},
						"valid_until": schema.StringAttribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *systemCertificatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config systemCertificatesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	items, err := d.client.List(ctx, systemCertificatePlural, nil)
	if err != nil {
		resp.Diagnostics.AddError("failed to list certificates", err.Error())
		return
	}
	out := make([]certificateItem, 0, len(items))
	for _, item := range items {
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		out = append(out, certificateItem{
			Descr:      strValue(getString(obj, "descr")),
			RefID:      strValue(getString(obj, "refid")),
			Caref:      strValue(getString(obj, "caref")),
			Type:       strValue(getString(obj, "type")),
			ValidUntil: strValue(getString(obj, "valid_until")),
		})
	}
	config.Certificates = out
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// pfsense_system_cas (data source)
// ---------------------------------------------------------------------------

type systemCAsDataSource struct{ client *client.Client }

var _ datasource.DataSource = (*systemCAsDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*systemCAsDataSource)(nil)

type caItem struct {
	Descr types.String `tfsdk:"descr"`
	RefID types.String `tfsdk:"refid"`
	Trust types.Bool   `tfsdk:"trust"`
	Crt   types.String `tfsdk:"crt"`
}

type systemCAsDataSourceModel struct {
	CAs []caItem `tfsdk:"cas"`
}

func NewSystemCAsDataSource() datasource.DataSource { return &systemCAsDataSource{} }

func (d *systemCAsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "pfsense_system_cas"
}
func (d *systemCAsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataSourceClient(ctx, req, resp)
}
func (d *systemCAsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists certificate authorities.",
		Attributes: map[string]schema.Attribute{
			"cas": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"descr": schema.StringAttribute{Computed: true},
						"refid": schema.StringAttribute{Computed: true},
						"trust": schema.BoolAttribute{Computed: true},
						"crt":   schema.StringAttribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *systemCAsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config systemCAsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	items, err := d.client.List(ctx, systemCAPlural, nil)
	if err != nil {
		resp.Diagnostics.AddError("failed to list certificate authorities", err.Error())
		return
	}
	out := make([]caItem, 0, len(items))
	for _, item := range items {
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		out = append(out, caItem{
			Descr: strValue(getString(obj, "descr")),
			RefID: strValue(getString(obj, "refid")),
			Trust: boolValue(getBool(obj, "trust")),
			Crt:   strValue(getString(obj, "crt")),
		})
	}
	config.CAs = out
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// pfsense_system_ca (data source — lookup by descr)
// ---------------------------------------------------------------------------

type systemCADataSource struct{ client *client.Client }

var _ datasource.DataSource = (*systemCADataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*systemCADataSource)(nil)

func NewSystemCADataSource() datasource.DataSource { return &systemCADataSource{} }

func (d *systemCADataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "pfsense_system_ca"
}
func (d *systemCADataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataSourceClient(ctx, req, resp)
}
func (d *systemCADataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a single certificate authority by its description (`descr`).",
		Attributes: map[string]schema.Attribute{
			"descr": schema.StringAttribute{Required: true, Description: "Name/description of the CA to look up."},
			"refid": schema.StringAttribute{Computed: true, Description: "Persistent unique ID assigned to the CA."},
			"trust": schema.BoolAttribute{Computed: true, Description: "Whether the CA is in the OS trust store."},
			"crt":   schema.StringAttribute{Computed: true, Description: "The CA public certificate (PEM)."},
		},
	}
}

func (d *systemCADataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config caItem
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	items, err := d.client.List(ctx, systemCAPlural, nil)
	if err != nil {
		resp.Diagnostics.AddError("failed to list certificate authorities", err.Error())
		return
	}
	want := config.Descr.ValueString()
	var available []string
	for _, item := range items {
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		descr := ""
		if s := getString(obj, "descr"); s != nil {
			descr = *s
		}
		available = append(available, fmt.Sprintf("%q", descr))
		if descr == want {
			config.Descr = types.StringValue(descr)
			config.RefID = strValue(getString(obj, "refid"))
			config.Trust = boolValue(getBool(obj, "trust"))
			config.Crt = strValue(getString(obj, "crt"))
			resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
			return
		}
	}
	resp.Diagnostics.AddError(
		"certificate authority not found",
		fmt.Sprintf("no CA with descr %q; available CAs: [%s]", want, strings.Join(available, ", ")),
	)
}

// ---------------------------------------------------------------------------
// pfsense_system_certificate (data source — lookup by descr)
// ---------------------------------------------------------------------------

type systemCertificateDataSource struct{ client *client.Client }

var _ datasource.DataSource = (*systemCertificateDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*systemCertificateDataSource)(nil)

func NewSystemCertificateDataSource() datasource.DataSource { return &systemCertificateDataSource{} }

func (d *systemCertificateDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "pfsense_system_certificate"
}
func (d *systemCertificateDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataSourceClient(ctx, req, resp)
}
func (d *systemCertificateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a single certificate by its description (`descr`).",
		Attributes: map[string]schema.Attribute{
			"descr":       schema.StringAttribute{Required: true, Description: "Name/description of the certificate to look up."},
			"refid":       schema.StringAttribute{Computed: true, Description: "Persistent unique ID assigned to the certificate."},
			"caref":       schema.StringAttribute{Computed: true, Description: "The `refid` of the CA that signed this certificate."},
			"type":        schema.StringAttribute{Computed: true, Description: "Certificate type (`server` or `user`)."},
			"valid_until": schema.StringAttribute{Computed: true, Description: "Certificate validity end date."},
		},
	}
}

func (d *systemCertificateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config certificateItem
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	items, err := d.client.List(ctx, systemCertificatePlural, nil)
	if err != nil {
		resp.Diagnostics.AddError("failed to list certificates", err.Error())
		return
	}
	want := config.Descr.ValueString()
	var available []string
	for _, item := range items {
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		descr, caref, typ := "", "", ""
		if s := getString(obj, "descr"); s != nil {
			descr = *s
		}
		if s := getString(obj, "caref"); s != nil {
			caref = *s
		}
		if s := getString(obj, "type"); s != nil {
			typ = *s
		}
		available = append(available, fmt.Sprintf("%q (type=%s, caref=%s)", descr, typ, caref))
		if descr == want {
			config.Descr = types.StringValue(descr)
			config.RefID = strValue(getString(obj, "refid"))
			config.Caref = strValue(getString(obj, "caref"))
			config.Type = strValue(getString(obj, "type"))
			config.ValidUntil = strValue(getString(obj, "valid_until"))
			resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
			return
		}
	}
	resp.Diagnostics.AddError(
		"certificate not found",
		fmt.Sprintf("no certificate with descr %q; available certificates: [%s]", want, strings.Join(available, ", ")),
	)
}
