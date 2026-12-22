// Package retained holds the record of the Azure servers that the delete of a
// DatabaseServer kept.
package retained

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
)

// ConfigMapName is the name of the ConfigMap that holds the records. The
// ConfigMap is in the namespace of the operator, so the delete of a product
// namespace does not remove it.
const ConfigMapName = "dis-pgsql-retained-servers"

// Record is the data that the operator needs to continue on a retained Azure
// server, when a DatabaseServer with the same namespace and name is created
// again. The resource ID is for the person who looks for the server in Azure.
type Record struct {
	Namespace               string `json:"namespace"`
	Name                    string `json:"name"`
	AzureName               string `json:"azureName"`
	ResourceID              string `json:"resourceId"`
	SubnetCIDR              string `json:"subnetCIDR,omitempty"`
	SkuName                 string `json:"skuName,omitempty"`
	AvailabilityZone        string `json:"availabilityZone,omitempty"`
	StandbyAvailabilityZone string `json:"standbyAvailabilityZone,omitempty"`
}

// Key returns the ConfigMap key of the record of a DatabaseServer. A namespace
// name has no dot, so two DatabaseServers never get the same key.
func Key(namespace, name string) string {
	return namespace + "." + name
}

// WithValuesOf returns the record with each empty value set to the value of
// earlier. A DatabaseServer that continues on a retained server, and that is
// deleted before Azure reports the server, does not have all values.
func (r Record) WithValuesOf(earlier *Record) Record {
	if earlier == nil {
		return r
	}
	r.AzureName = cmp.Or(r.AzureName, earlier.AzureName)
	r.SubnetCIDR = cmp.Or(r.SubnetCIDR, earlier.SubnetCIDR)
	r.SkuName = cmp.Or(r.SkuName, earlier.SkuName)
	r.AvailabilityZone = cmp.Or(r.AvailabilityZone, earlier.AvailabilityZone)
	r.StandbyAvailabilityZone = cmp.Or(r.StandbyAvailabilityZone, earlier.StandbyAvailabilityZone)
	return r
}

// Encode returns the ConfigMap value of a record.
func Encode(record Record) (string, error) {
	value, err := json.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("encode the record of the retained server %s: %w", Key(record.Namespace, record.Name), err)
	}
	return string(value), nil
}

// Find returns the record of a DatabaseServer, or nil when data has none.
func Find(data map[string]string, namespace, name string) (*Record, error) {
	key := Key(namespace, name)
	value, ok := data[key]
	if !ok {
		return nil, nil
	}
	var record Record
	if err := json.Unmarshal([]byte(value), &record); err != nil {
		return nil, fmt.Errorf("read the record %q of a retained server: %w", key, err)
	}
	return &record, nil
}

// Subnets returns the subnets of all records in data. A record that the
// operator cannot read is an error, because its subnet is then not known.
func Subnets(data map[string]string) ([]string, error) {
	var subnets []string
	for key, value := range data {
		var record Record
		if err := json.Unmarshal([]byte(value), &record); err != nil {
			return nil, fmt.Errorf("read the record %q of a retained server: %w", key, err)
		}
		if record.SubnetCIDR != "" {
			subnets = append(subnets, record.SubnetCIDR)
		}
	}
	slices.Sort(subnets)
	return subnets, nil
}
