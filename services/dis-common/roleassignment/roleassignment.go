// Package roleassignment builds Azure Service Operator (ASO) RoleAssignment
// objects. The DIS operators use these objects to give an Entra principal an
// Azure role on an Azure resource. The package only builds objects. It does
// not read or write the cluster.
//
// The name of a role assignment in Azure is a GUID. It must be unique in the
// Entra tenant. ASO cannot change it after it creates the role assignment.
// Thus each operator keeps its own seed for this name, and AzureName makes
// the GUID from the seed.
package roleassignment

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	authorizationv1 "github.com/Azure/azure-service-operator/v2/api/authorization/v1api20220401"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Principal is the Entra principal that gets the role.
type Principal struct {
	// ID is the Entra object ID of the principal.
	ID string
	// Type is the Azure principal type. With the type, Azure can create the
	// role assignment for a new principal before Entra replicates it.
	Type authorizationv1.RoleAssignmentProperties_PrincipalType
}

// ManagedIdentity returns the principal of a managed identity, for example the
// identity of an ApplicationIdentity. Azure gives a managed identity the
// principal type ServicePrincipal.
func ManagedIdentity(objectID string) Principal {
	return Principal{ID: objectID, Type: authorizationv1.RoleAssignmentProperties_PrincipalType_ServicePrincipal}
}

// ServicePrincipal returns the principal of an Entra service principal.
func ServicePrincipal(objectID string) Principal {
	return Principal{ID: objectID, Type: authorizationv1.RoleAssignmentProperties_PrincipalType_ServicePrincipal}
}

// Group returns the principal of an Entra group.
func Group(objectID string) Principal {
	return Principal{ID: objectID, Type: authorizationv1.RoleAssignmentProperties_PrincipalType_Group}
}

// RoleByID returns the reference to a role definition by its ARM ID:
// /subscriptions/<subscriptionID>/providers/Microsoft.Authorization/roleDefinitions/<roleID>.
// roleID is the GUID of the role, for example the GUID of an Azure built-in
// role.
func RoleByID(subscriptionID, roleID string) genruntime.WellKnownResourceReference {
	return genruntime.WellKnownResourceReference{
		ResourceReference: genruntime.ResourceReference{
			ARMID: "/subscriptions/" + subscriptionID + "/providers/Microsoft.Authorization/roleDefinitions/" + roleID,
		},
	}
}

// RoleByName returns the reference to an Azure built-in role by its name, for
// example "Reader". ASO finds the role definition for the name.
func RoleByName(name string) genruntime.WellKnownResourceReference {
	return genruntime.WellKnownResourceReference{WellKnownName: name}
}

// AzureName returns the deterministic Azure name of a role assignment. The
// name is the version 5 UUID (SHA-1) of the seed in the URL namespace.
// AzureName joins the parts of the seed with "/". The same seed always gives
// the same name.
//
// The name must be unique in the Entra tenant, not only in the cluster or the
// subscription. Thus the seed must contain the principal ID, the role, and a
// value for the scope. The value for the scope must be unique in the tenant.
// Use the ARM ID of the Azure resource, or its Azure name if no other Azure
// resource can have that name. For example, no two storage accounts have the
// same name, but two blob containers can. The Kubernetes namespace and object
// name are not sufficient for a new seed, because the same namespace and name
// can exist on other clusters.
//
// ("a/b", "c") and ("a", "b/c") give the same name, because of the "/"
// between the parts. A GUID in upper case and the same GUID in lower case
// give different names. Do not give an empty part: a seed without values
// gives the same name to different role assignments.
//
// Do not change the seed of a role assignment that exists, even if the seed
// does not obey this rule. A new seed gives a new name, and Azure does not
// accept a second role assignment for the same principal, role and scope.
func AzureName(seed ...string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(strings.Join(seed, "/"))).String()
}

// Params contains the values of one RoleAssignment. Each field is required,
// unless its comment says that it is optional.
type Params struct {
	// Name is the name of the Kubernetes object.
	Name string
	// Namespace is the namespace of the Kubernetes object. An owner that is
	// an ASO object must be in this namespace.
	Namespace string
	// Labels are the labels of the Kubernetes object. This field is optional.
	Labels map[string]string
	// Annotations are the annotations of the Kubernetes object, for example
	// the ASO reconcile policy. This field is optional.
	Annotations map[string]string

	// AzureName is the name of the role assignment in Azure, a GUID in the
	// form xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx. The function AzureName makes
	// it from a seed.
	AzureName string
	// Owner is the scope of the role assignment. It is the ASO object of the
	// Azure resource (group, kind and name), or the ARM ID of the resource.
	Owner genruntime.ArbitraryOwnerReference
	// Principal is the Entra principal that gets the role.
	Principal Principal
	// Role is the role definition. Use RoleByID or RoleByName.
	Role genruntime.WellKnownResourceReference
}

// Build returns the ASO RoleAssignment for p, or an error when a required
// field is empty or not valid. Build does not trim or change the values, so
// the caller trims them before it makes the seed. Build does not check the
// full form of an ARM ID or the value of the principal type. The ASO CRD
// checks them when the caller applies the object. Build does not set an owner
// reference on the Kubernetes object. The caller sets one when Kubernetes must
// delete the RoleAssignment together with the custom resource of the caller.
func Build(p Params) (*authorizationv1.RoleAssignment, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}

	owner := p.Owner
	role := p.Role
	principalID := p.Principal.ID
	principalType := p.Principal.Type

	return &authorizationv1.RoleAssignment{
		ObjectMeta: metav1.ObjectMeta{
			Name:        p.Name,
			Namespace:   p.Namespace,
			Labels:      maps.Clone(p.Labels),
			Annotations: maps.Clone(p.Annotations),
		},
		Spec: authorizationv1.RoleAssignment_Spec{
			AzureName:               p.AzureName,
			Owner:                   &owner,
			PrincipalId:             &principalID,
			PrincipalType:           &principalType,
			RoleDefinitionReference: &role,
		},
	}, nil
}

func (p Params) validate() error {
	var errs []error
	for _, field := range []struct{ name, value string }{
		{"the name", p.Name},
		{"the namespace", p.Namespace},
		{"the Azure name", p.AzureName},
		{"the principal ID", p.Principal.ID},
		{"the principal type", string(p.Principal.Type)},
	} {
		if blank(field.value) {
			errs = append(errs, fmt.Errorf("%s must not be empty", field.name))
		}
	}

	if !blank(p.AzureName) && !isGUID(p.AzureName) {
		errs = append(errs, fmt.Errorf("the Azure name %q is not a GUID", p.AzureName))
	}

	owner := p.Owner
	byObject := !blank(owner.Group) && !blank(owner.Kind) && !blank(owner.Name) && owner.ARMID == ""
	byARMID := !blank(owner.ARMID) && owner.Group == "" && owner.Kind == "" && owner.Name == ""
	if !byObject && !byARMID {
		errs = append(errs, errors.New("the owner must have a group, a kind and a name, or only an ARM ID"))
	}

	role := p.Role
	noObject := role.Group == "" && role.Kind == "" && role.Name == ""
	byID := noObject && !blank(role.ARMID) && role.WellKnownName == ""
	byName := noObject && !blank(role.WellKnownName) && role.ARMID == ""
	switch {
	case !byID && !byName:
		errs = append(errs, errors.New("the role must have only an ARM ID or only a well-known name"))
	case byID && (strings.Contains(role.ARMID, "//") || strings.HasSuffix(role.ARMID, "/")):
		errs = append(errs, fmt.Errorf("the role ARM ID %q has an empty part", role.ARMID))
	}

	return errors.Join(errs...)
}

func blank(s string) bool {
	return strings.TrimSpace(s) == ""
}

// isGUID reports whether s is a GUID in the form
// xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx.
func isGUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil && len(s) == len(uuid.Nil.String())
}
