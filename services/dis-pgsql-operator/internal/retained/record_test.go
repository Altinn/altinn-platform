package retained

import (
	"reflect"
	"testing"
)

const (
	testNamespace = "team-a"
	testName      = "app-one-db"
	testSubnet    = "10.100.1.0/28"
)

func TestFindReturnsTheEncodedRecord(t *testing.T) {
	record := Record{
		Namespace:               testNamespace,
		Name:                    testName,
		AzureName:               "app-one-db-test",
		ResourceID:              "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.DBforPostgreSQL/flexibleServers/app-one-db-test",
		SubnetCIDR:              testSubnet,
		SkuName:                 "Standard_D4ads_v5",
		AvailabilityZone:        "1",
		StandbyAvailabilityZone: "2",
	}
	value, err := Encode(record)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	data := map[string]string{Key(testNamespace, testName): value}

	got, err := Find(data, testNamespace, testName)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got == nil || !reflect.DeepEqual(*got, record) {
		t.Fatalf("Find = %+v, want %+v", got, record)
	}

	if got, err := Find(data, testNamespace, "app-two-db"); err != nil || got != nil {
		t.Fatalf("Find of a server without a record = %+v, %v, want nil, nil", got, err)
	}
}

func TestWithValuesOfKeepsTheValuesThatTheRecordDoesNotHave(t *testing.T) {
	earlier := &Record{
		AzureName: testName, ResourceID: "old-id", SubnetCIDR: testSubnet,
		SkuName: "Standard_D4s_v3", AvailabilityZone: "3", StandbyAvailabilityZone: "1",
	}
	got := Record{Namespace: testNamespace, Name: testName, ResourceID: "new-id", AvailabilityZone: "2"}.WithValuesOf(earlier)
	want := Record{
		Namespace: testNamespace, Name: testName, AzureName: testName, ResourceID: "new-id",
		SubnetCIDR: testSubnet, SkuName: "Standard_D4s_v3", AvailabilityZone: "2", StandbyAvailabilityZone: "1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("WithValuesOf = %+v, want %+v", got, want)
	}
	if got := want.WithValuesOf(nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("WithValuesOf(nil) = %+v, want %+v", got, want)
	}
}

func TestFindRejectsAValueThatIsNotARecord(t *testing.T) {
	data := map[string]string{Key(testNamespace, testName): "not json"}
	if _, err := Find(data, testNamespace, testName); err == nil {
		t.Fatalf("Find returned no error for a value that is not a record")
	}
}

func TestSubnets(t *testing.T) {
	data := map[string]string{
		"a.one": `{"namespace":"a","name":"one","subnetCIDR":"10.100.1.16/28"}`,
		"a.two": `{"namespace":"a","name":"two","subnetCIDR":"` + testSubnet + `"}`,
		// A shared server has no subnet from the catalog.
		"b.one": `{"namespace":"b","name":"one"}`,
	}
	got, err := Subnets(data)
	if err != nil {
		t.Fatalf("Subnets: %v", err)
	}
	if want := []string{testSubnet, "10.100.1.16/28"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Subnets = %v, want %v", got, want)
	}

	data["c.one"] = "not json"
	if _, err := Subnets(data); err == nil {
		t.Fatalf("Subnets returned no error for a value that is not a record")
	}
}
