package provider

import (
	"context"
	"fmt"

	"github.com/elacy/terraform-provider-pfsense/v2/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ---------------------------------------------------------------------------
// pfsense_system_ca
//
// Certificate authorities are addressed by array index, but they expose a
// persistent `refid` (UID) that we use as the Terraform identifier.
// ---------------------------------------------------------------------------

type systemCAResource struct{ client *client.Client }

var _ resource.Resource = (*systemCAResource)(nil)
var _ resource.ResourceWithConfigure = (*systemCAResource)(nil)
var _ resource.ResourceWithImportState = (*systemCAResource)(nil)

const (
	systemCAPlural   = "/api/v2/system/certificate_authorities"
	systemCASingular = "/api/v2/system/certificate_authority"
)

type systemCAModel struct {
	ID           types.String `tfsdk:"id"`
	Descr        types.String `tfsdk:"descr"`
	RefID        types.String `tfsdk:"refid"`
	Trust        types.Bool   `tfsdk:"trust"`
	RandomSerial types.Bool   `tfsdk:"randomserial"`
	Serial       types.Int64  `tfsdk:"serial"`
	Crt          types.String `tfsdk:"crt"`
	Prv          types.String `tfsdk:"prv"`
}

func NewSystemCAResource() resource.Resource { return &systemCAResource{} }

func (r *systemCAResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "pfsense_system_ca"
}
func (r *systemCAResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = resourceClient(ctx, req, resp)
}
func (r *systemCAResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a certificate authority (CA).",
		Attributes: map[string]schema.Attribute{
			"id":           computedIDAttribute(),
			"descr":        requiredStringAttribute("Name/description of the CA."),
			"refid":        schema.StringAttribute{Computed: true, Description: "Persistent unique ID assigned to the CA."},
			"trust":        optionalBoolAttribute("Add this CA to the trust store."),
			"randomserial": optionalBoolAttribute("Use a random serial number for certificates."),
			"serial":       optionalIntAttribute("Next certificate serial number."),
			"crt":          schema.StringAttribute{Required: true, Sensitive: true, Description: "The CA certificate (base64)."},
			"prv":          schema.StringAttribute{Optional: true, Sensitive: true, Description: "The CA private key (base64)."},
		},
	}
}

func (r *systemCAResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemCAModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	payload := map[string]any{}
	setString(payload, "descr", plan.Descr)
	setBool(payload, "trust", plan.Trust)
	setBool(payload, "randomserial", plan.RandomSerial)
	setInt(payload, "serial", plan.Serial)
	setString(payload, "crt", plan.Crt)
	setString(payload, "prv", plan.Prv)
	raw, err := r.client.Create(ctx, systemCASingular, payload)
	if err != nil {
		resp.Diagnostics.AddError("failed to create CA", err.Error())
		return
	}
	// `refid` is computed and doubles as the identifier, so it has to be known
	// after apply; the create response is the only place it is reported.
	created, err := decodeObject(raw)
	if err != nil {
		resp.Diagnostics.AddError("failed to create CA", err.Error())
		return
	}
	if refid := getString(created, "refid"); refid != nil {
		plan.RefID = types.StringValue(*refid)
		plan.ID = types.StringValue(*refid)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemCAResource) findRefID(ctx context.Context, refid string) (any, map[string]any, bool, error) {
	return findByKey(ctx, r.client, systemCAPlural, "refid", refid)
}

func (r *systemCAResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemCAModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := state.RefID.ValueString()
	if refid == "" {
		refid = state.ID.ValueString()
	}
	_, obj, found, err := r.findRefID(ctx, refid)
	if err != nil {
		resp.Diagnostics.AddError("failed to read CA", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(refid)
	state.RefID = types.StringValue(refid)
	state.Descr = strValue(getString(obj, "descr"))
	state.Trust = boolValue(getBool(obj, "trust"))
	state.RandomSerial = boolValue(getBool(obj, "randomserial"))
	state.Serial = intValue(getInt(obj, "serial"))
	state.Crt = strValue(getString(obj, "crt"))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *systemCAResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan systemCAModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := plan.RefID.ValueString()
	if refid == "" {
		refid = plan.ID.ValueString()
	}
	id, _, found, err := r.findRefID(ctx, refid)
	if err != nil || !found {
		if err != nil {
			resp.Diagnostics.AddError("failed to update CA", err.Error())
		} else {
			resp.Diagnostics.AddError("CA not found", "CA "+refid+" no longer exists")
		}
		return
	}
	payload := map[string]any{"id": id}
	setString(payload, "descr", plan.Descr)
	setBool(payload, "trust", plan.Trust)
	setBool(payload, "randomserial", plan.RandomSerial)
	setInt(payload, "serial", plan.Serial)
	setString(payload, "crt", plan.Crt)
	setString(payload, "prv", plan.Prv)
	raw, err := r.client.Update(ctx, systemCASingular, payload)
	if err != nil {
		resp.Diagnostics.AddError("failed to update CA", err.Error())
		return
	}
	// The plan leaves every computed attribute unknown, so they have to be filled
	// in from the update response before the state is written back.
	updated, err := decodeObject(raw)
	if err != nil {
		resp.Diagnostics.AddError("failed to update CA", err.Error())
		return
	}
	if got := getString(updated, "refid"); got != nil {
		refid = *got
	}
	plan.RefID = types.StringValue(refid)
	plan.ID = types.StringValue(refid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemCAResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state systemCAModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := state.RefID.ValueString()
	if refid == "" {
		refid = state.ID.ValueString()
	}
	id, _, found, err := r.findRefID(ctx, refid)
	if err != nil {
		resp.Diagnostics.AddError("failed to delete CA", err.Error())
		return
	}
	if !found {
		return
	}
	if err := r.client.Delete(ctx, systemCASingular, client.Query{}.Set("id", formatID(id))); err != nil {
		resp.Diagnostics.AddError("failed to delete CA", err.Error())
	}
}

func (r *systemCAResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ---------------------------------------------------------------------------
// pfsense_system_certificate
// ---------------------------------------------------------------------------

type systemCertificateResource struct{ client *client.Client }

var _ resource.Resource = (*systemCertificateResource)(nil)
var _ resource.ResourceWithConfigure = (*systemCertificateResource)(nil)
var _ resource.ResourceWithImportState = (*systemCertificateResource)(nil)

const (
	systemCertificatePlural   = "/api/v2/system/certificates"
	systemCertificateSingular = "/api/v2/system/certificate"
)

type systemCertificateModel struct {
	ID         types.String `tfsdk:"id"`
	Descr      types.String `tfsdk:"descr"`
	RefID      types.String `tfsdk:"refid"`
	Type       types.String `tfsdk:"type"`
	CA         types.String `tfsdk:"caref"`
	Crt        types.String `tfsdk:"crt"`
	Prv        types.String `tfsdk:"prv"`
	CSR        types.String `tfsdk:"csr"`
	ValidFrom  types.String `tfsdk:"valid_from"`
	ValidUntil types.String `tfsdk:"valid_until"`
}

func NewSystemCertificateResource() resource.Resource { return &systemCertificateResource{} }

func (r *systemCertificateResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "pfsense_system_certificate"
}
func (r *systemCertificateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = resourceClient(ctx, req, resp)
}
func (r *systemCertificateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a certificate.",
		Attributes: map[string]schema.Attribute{
			"id":          computedIDAttribute(),
			"descr":       requiredStringAttribute("Name/description of the certificate."),
			"refid":       schema.StringAttribute{Computed: true, Description: "Persistent unique ID assigned to the certificate."},
			"type":        optionalStringAttribute("Certificate type (default `server`)."),
			"caref":       schema.StringAttribute{Computed: true, Description: "The CA that signed this certificate."},
			"crt":         schema.StringAttribute{Required: true, Sensitive: true, Description: "The certificate (base64)."},
			"prv":         schema.StringAttribute{Required: true, Sensitive: true, Description: "The private key (base64)."},
			"csr":         schema.StringAttribute{Computed: true, Description: "The certificate signing request (base64)."},
			"valid_from":  schema.StringAttribute{Computed: true, Description: "Certificate validity start date."},
			"valid_until": schema.StringAttribute{Computed: true, Description: "Certificate validity end date."},
		},
	}
}

func (r *systemCertificateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemCertificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	payload := map[string]any{}
	setString(payload, "descr", plan.Descr)
	setString(payload, "type", plan.Type)
	setString(payload, "crt", plan.Crt)
	setString(payload, "prv", plan.Prv)
	raw, err := r.client.Create(ctx, systemCertificateSingular, payload)
	if err != nil {
		resp.Diagnostics.AddError("failed to create certificate", err.Error())
		return
	}
	// The create response is the only place the assigned refid appears; the rest
	// of the computed attributes are read back from the collection.
	created, err := decodeObject(raw)
	if err != nil {
		resp.Diagnostics.AddError("failed to create certificate", err.Error())
		return
	}
	refid := getString(created, "refid")
	if refid == nil {
		resp.Diagnostics.AddError("failed to create certificate", "the API did not report a refid for the new certificate")
		return
	}
	if err := r.setComputed(ctx, *refid, &plan); err != nil {
		resp.Diagnostics.AddError("failed to create certificate", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// setComputed fills in every attribute the system assigns — `refid`, the
// resolved `caref`, the signing request and the validity window — which the plan
// leaves unknown and which an apply may not leave unknown.
//
// The values are read back from the collection rather than taken from the
// mutation response because the two disagree on how they spell an absent field:
// a certificate imported from an existing key pair has no CSR, which the create
// and update responses report as null and the collection as an empty string.
// Reading back keeps the value an apply stores identical to the one a later
// refresh or an import produces.
func (r *systemCertificateResource) setComputed(ctx context.Context, refid string, m *systemCertificateModel) error {
	_, obj, found, err := findByKey(ctx, r.client, systemCertificatePlural, "refid", refid)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("certificate %s is not present after apply", refid)
	}
	m.ID = types.StringValue(refid)
	m.RefID = types.StringValue(refid)
	m.CA = strValue(getString(obj, "caref"))
	m.CSR = strValue(getString(obj, "csr"))
	m.ValidFrom = strValue(getString(obj, "valid_from"))
	m.ValidUntil = strValue(getString(obj, "valid_until"))
	return nil
}

func (r *systemCertificateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemCertificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := state.RefID.ValueString()
	if refid == "" {
		refid = state.ID.ValueString()
	}
	_, obj, found, err := findByKey(ctx, r.client, systemCertificatePlural, "refid", refid)
	if err != nil {
		resp.Diagnostics.AddError("failed to read certificate", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(refid)
	state.RefID = types.StringValue(refid)
	state.Descr = strValue(getString(obj, "descr"))
	state.Type = strValue(getString(obj, "type"))
	state.CA = strValue(getString(obj, "caref"))
	state.Crt = strValue(getString(obj, "crt"))
	state.CSR = strValue(getString(obj, "csr"))
	state.ValidFrom = strValue(getString(obj, "valid_from"))
	state.ValidUntil = strValue(getString(obj, "valid_until"))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *systemCertificateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan systemCertificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := plan.RefID.ValueString()
	if refid == "" {
		refid = plan.ID.ValueString()
	}
	id, _, found, err := findByKey(ctx, r.client, systemCertificatePlural, "refid", refid)
	if err != nil || !found {
		if err != nil {
			resp.Diagnostics.AddError("failed to update certificate", err.Error())
		} else {
			resp.Diagnostics.AddError("certificate not found", "certificate "+refid+" no longer exists")
		}
		return
	}
	payload := map[string]any{"id": id}
	setString(payload, "descr", plan.Descr)
	setString(payload, "type", plan.Type)
	setString(payload, "crt", plan.Crt)
	setString(payload, "prv", plan.Prv)
	if _, err := r.client.Update(ctx, systemCertificateSingular, payload); err != nil {
		resp.Diagnostics.AddError("failed to update certificate", err.Error())
		return
	}
	if err := r.setComputed(ctx, refid, &plan); err != nil {
		resp.Diagnostics.AddError("failed to update certificate", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemCertificateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state systemCertificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := state.RefID.ValueString()
	if refid == "" {
		refid = state.ID.ValueString()
	}
	id, _, found, err := findByKey(ctx, r.client, systemCertificatePlural, "refid", refid)
	if err != nil {
		resp.Diagnostics.AddError("failed to delete certificate", err.Error())
		return
	}
	if !found {
		return
	}
	if err := r.client.Delete(ctx, systemCertificateSingular, client.Query{}.Set("id", formatID(id))); err != nil {
		resp.Diagnostics.AddError("failed to delete certificate", err.Error())
	}
}

func (r *systemCertificateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ---------------------------------------------------------------------------
// pfsense_system_certificate_generated
//
// Generates and signs a certificate server-side on pfSense via
// POST /api/v2/system/certificate/generate, so neither the CA private key nor
// the generated certificate private key ever leaves pfSense.
// ---------------------------------------------------------------------------

type systemCertificateGeneratedResource struct{ client *client.Client }

var _ resource.Resource = (*systemCertificateGeneratedResource)(nil)
var _ resource.ResourceWithConfigure = (*systemCertificateGeneratedResource)(nil)
var _ resource.ResourceWithImportState = (*systemCertificateGeneratedResource)(nil)

const systemCertificateGeneratePath = "/api/v2/system/certificate/generate"

type systemCertificateGeneratedModel struct {
	ID                   types.String `tfsdk:"id"`
	RefID                types.String `tfsdk:"refid"`
	Descr                types.String `tfsdk:"descr"`
	Caref                types.String `tfsdk:"caref"`
	Type                 types.String `tfsdk:"type"`
	Keytype              types.String `tfsdk:"keytype"`
	Keylen               types.Int64  `tfsdk:"keylen"`
	ECName               types.String `tfsdk:"ecname"`
	DigestAlg            types.String `tfsdk:"digest_alg"`
	Lifetime             types.Int64  `tfsdk:"lifetime"`
	DNCommonName         types.String `tfsdk:"dn_commonname"`
	DNCountry            types.String `tfsdk:"dn_country"`
	DNState              types.String `tfsdk:"dn_state"`
	DNCity               types.String `tfsdk:"dn_city"`
	DNOrganization       types.String `tfsdk:"dn_organization"`
	DNOrganizationalUnit types.String `tfsdk:"dn_organizationalunit"`
	DNDNSSans            types.List   `tfsdk:"dn_dns_sans"`
	DNEmailSans          types.List   `tfsdk:"dn_email_sans"`
	DNIPSans             types.List   `tfsdk:"dn_ip_sans"`
	DNURISans            types.List   `tfsdk:"dn_uri_sans"`
	Crt                  types.String `tfsdk:"crt"`
	ValidFrom            types.String `tfsdk:"valid_from"`
	ValidUntil           types.String `tfsdk:"valid_until"`
}

func NewSystemCertificateGeneratedResource() resource.Resource {
	return &systemCertificateGeneratedResource{}
}

func (r *systemCertificateGeneratedResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "pfsense_system_certificate_generated"
}

func (r *systemCertificateGeneratedResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = resourceClient(ctx, req, resp)
}

func (r *systemCertificateGeneratedResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	reqStrReplace := func(desc string, vals ...validator.String) schema.StringAttribute {
		return schema.StringAttribute{
			Required:      true,
			Description:   desc,
			Validators:    vals,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}
	}
	optStrReplace := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:      true,
			Description:   desc,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}
	}
	optIntReplace := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{
			Optional:      true,
			Description:   desc,
			PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
		}
	}
	optListReplace := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{
			ElementType:   types.StringType,
			Optional:      true,
			Description:   desc,
			PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
		}
	}

	resp.Schema = schema.Schema{
		Description: "Generates and signs a certificate on pfSense using an existing CA (`/api/v2/system/certificate/generate`).",
		Attributes: map[string]schema.Attribute{
			"id":                    computedIDAttribute(),
			"refid":                 constantComputedStringAttribute("Persistent unique ID assigned to the certificate."),
			"descr":                 reqStrReplace("Descriptive name of the certificate."),
			"caref":                 reqStrReplace("The `refid` of the pfSense CA that signs this certificate."),
			"type":                  reqStrReplace("Certificate type (`server` or `user`).", stringvalidator.OneOf("server", "user")),
			"keytype":               reqStrReplace("Key pair type (`RSA` or `ECDSA`).", stringvalidator.OneOf("RSA", "ECDSA")),
			"keylen":                optIntReplace("RSA key length in bits (required when `keytype` is `RSA`)."),
			"ecname":                optStrReplace("Elliptic curve name (required when `keytype` is `ECDSA`)."),
			"digest_alg":            reqStrReplace("Signing digest algorithm (e.g. `sha256`, `sha384`)."),
			"lifetime":              optIntReplace("Certificate validity period in days (default 3650)."),
			"dn_commonname":         reqStrReplace("X.509 Common Name (CN)."),
			"dn_country":            optStrReplace("X.509 Country (C)."),
			"dn_state":              optStrReplace("X.509 State/Province (ST)."),
			"dn_city":               optStrReplace("X.509 City/Locality (L)."),
			"dn_organization":       optStrReplace("X.509 Organization (O)."),
			"dn_organizationalunit": optStrReplace("X.509 Organizational Unit (OU)."),
			"dn_dns_sans":           optListReplace("DNS Subject Alternative Names (SANs)."),
			"dn_email_sans":         optListReplace("Email Subject Alternative Names (SANs)."),
			"dn_ip_sans":            optListReplace("IP Subject Alternative Names (SANs)."),
			"dn_uri_sans":           optListReplace("URI Subject Alternative Names (SANs)."),
			"crt":                   constantComputedStringAttribute("The generated X.509 public certificate (PEM)."),
			"valid_from":            constantComputedStringAttribute("Certificate validity start date."),
			"valid_until":           constantComputedStringAttribute("Certificate validity end date."),
		},
	}
}

func (r *systemCertificateGeneratedResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemCertificateGeneratedModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	payload := map[string]any{}
	setString(payload, "descr", plan.Descr)
	setString(payload, "caref", plan.Caref)
	setString(payload, "type", plan.Type)
	setString(payload, "keytype", plan.Keytype)
	setInt(payload, "keylen", plan.Keylen)
	setString(payload, "ecname", plan.ECName)
	setString(payload, "digest_alg", plan.DigestAlg)
	setInt(payload, "lifetime", plan.Lifetime)
	setString(payload, "dn_commonname", plan.DNCommonName)
	setString(payload, "dn_country", plan.DNCountry)
	setString(payload, "dn_state", plan.DNState)
	setString(payload, "dn_city", plan.DNCity)
	setString(payload, "dn_organization", plan.DNOrganization)
	setString(payload, "dn_organizationalunit", plan.DNOrganizationalUnit)
	setStringList(payload, "dn_dns_sans", plan.DNDNSSans)
	setStringList(payload, "dn_email_sans", plan.DNEmailSans)
	setStringList(payload, "dn_ip_sans", plan.DNIPSans)
	setStringList(payload, "dn_uri_sans", plan.DNURISans)

	raw, err := r.client.Create(ctx, systemCertificateGeneratePath, payload)
	if err != nil {
		resp.Diagnostics.AddError("failed to generate certificate", err.Error())
		return
	}
	created, err := decodeObject(raw)
	if err != nil {
		resp.Diagnostics.AddError("failed to generate certificate", err.Error())
		return
	}
	refid := getString(created, "refid")
	if refid == nil {
		resp.Diagnostics.AddError("failed to generate certificate", "the API did not report a refid for the new certificate")
		return
	}
	_, obj, found, err := findByKey(ctx, r.client, systemCertificatePlural, "refid", *refid)
	if err != nil {
		resp.Diagnostics.AddError("failed to read generated certificate", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("failed to read generated certificate", fmt.Sprintf("certificate %s is not present after generate", *refid))
		return
	}
	plan.ID = types.StringValue(*refid)
	plan.RefID = types.StringValue(*refid)
	plan.Crt = strValue(getString(obj, "crt"))
	plan.ValidFrom = strValue(getString(obj, "valid_from"))
	plan.ValidUntil = strValue(getString(obj, "valid_until"))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemCertificateGeneratedResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemCertificateGeneratedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := state.RefID.ValueString()
	if refid == "" {
		refid = state.ID.ValueString()
	}
	_, obj, found, err := findByKey(ctx, r.client, systemCertificatePlural, "refid", refid)
	if err != nil {
		resp.Diagnostics.AddError("failed to read generated certificate", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(refid)
	state.RefID = types.StringValue(refid)
	state.Descr = strValue(getString(obj, "descr"))
	state.Caref = strValue(getString(obj, "caref"))
	state.Type = strValue(getString(obj, "type"))
	state.Crt = strValue(getString(obj, "crt"))
	state.ValidFrom = strValue(getString(obj, "valid_from"))
	state.ValidUntil = strValue(getString(obj, "valid_until"))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *systemCertificateGeneratedResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("update not supported", "All mutable attributes require replacement for generated certificates.")
}

func (r *systemCertificateGeneratedResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state systemCertificateGeneratedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	refid := state.RefID.ValueString()
	if refid == "" {
		refid = state.ID.ValueString()
	}
	id, _, found, err := findByKey(ctx, r.client, systemCertificatePlural, "refid", refid)
	if err != nil {
		resp.Diagnostics.AddError("failed to delete generated certificate", err.Error())
		return
	}
	if !found {
		return
	}
	if err := r.client.Delete(ctx, systemCertificateSingular, client.Query{}.Set("id", formatID(id))); err != nil {
		resp.Diagnostics.AddError("failed to delete generated certificate", err.Error())
	}
}

func (r *systemCertificateGeneratedResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
