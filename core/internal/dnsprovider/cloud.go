package dnsprovider

import (
	"net/http"
	"strings"

	"github.com/libdns/alidns"
	"github.com/libdns/huaweicloud"
	"github.com/libdns/oraclecloud"
	"github.com/libdns/tencentcloud"

	"github.com/rualens/rualens/core/internal/apimsg"
)

// Cloud platforms served by their libdns modules. The modules that cannot
// list zones take them by hand.
func init() {
	Register(Kind{
		ID: "oraclecloud", Name: "Oracle Cloud Infrastructure DNS", Group: GroupCloud, ListsZones: true,
		Fields: []Field{
			{Key: "tenancy_ocid", Label: "Tenancy OCID", Type: FieldText, Placeholder: "ocid1.tenancy.oc1..", Validate: validateOCID},
			{Key: "user_ocid", Label: "User OCID", Type: FieldText, Placeholder: "ocid1.user.oc1..", Validate: validateOCID,
				Help: "A user in a group whose policy allows \"manage dns\" in the compartment of the zones."},
			{Key: "fingerprint", Label: "Key fingerprint", Type: FieldText,
				Help: "The fingerprint of the API key added to the user."},
			{Key: "private_key", Label: "Private key", Type: FieldTextarea, Secret: true, Validate: validatePEM,
				Help: "The PEM private key of the API key."},
			{Key: "private_key_passphrase", Label: "Private key passphrase", Type: FieldPassword, Secret: true, Optional: true},
			{Key: "region", Label: "Region", Type: FieldText, Placeholder: "eu-frankfurt-1", Validate: validateName},
			{Key: "compartment_ocid", Label: "Compartment OCID", Type: FieldText, Optional: true, Validate: validateOCID,
				Help: "The compartment of the zones; the tenancy when left empty."},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			// api_key with every value given: the module never falls back
			// to a config file, environment variables or instance
			// principals of the server.
			return &oraclecloud.Provider{
				Auth: "api_key", TenancyOCID: v["tenancy_ocid"], UserOCID: v["user_ocid"], Fingerprint: v["fingerprint"],
				PrivateKey: v["private_key"], PrivateKeyPassphrase: v["private_key_passphrase"], Region: v["region"],
				Scope: "GLOBAL", CompartmentID: v["compartment_ocid"],
			}, nil
		},
	})
	Register(Kind{
		ID: "alidns", Name: "Alibaba Cloud DNS", Group: GroupCloud,
		Fields: []Field{
			{Key: "access_key_id", Label: "AccessKey ID", Type: FieldText,
				Help: "The AccessKey of a RAM user with the AliyunDNSFullAccess policy."},
			{Key: "access_key_secret", Label: "AccessKey secret", Type: FieldPassword, Secret: true},
			{Key: "region", Label: "Region", Type: FieldText, Optional: true, Placeholder: "cn-hangzhou", Validate: validateName},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &alidns.Provider{CredentialInfo: alidns.CredentialInfo{
				AccessKeyID: v["access_key_id"], AccessKeySecret: v["access_key_secret"], RegionID: v["region"],
			}}, nil
		},
	})
	Register(Kind{
		ID: "tencentcloud", Name: "Tencent Cloud DNSPod", Group: GroupCloud,
		Fields: []Field{
			{Key: "secret_id", Label: "SecretId", Type: FieldText,
				Help: "An API key of a CAM user with the QcloudDNSPodFullAccess policy."},
			{Key: "secret_key", Label: "SecretKey", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &tencentcloud.Provider{SecretId: v["secret_id"], SecretKey: v["secret_key"]}, nil
		},
	})
	Register(Kind{
		ID: "huaweicloud", Name: "Huawei Cloud DNS", Group: GroupCloud,
		Fields: []Field{
			{Key: "access_key_id", Label: "Access key ID", Type: FieldText,
				Help: "The access key of an IAM user with the DNS FullAccess policy."},
			{Key: "secret_access_key", Label: "Secret access key", Type: FieldPassword, Secret: true},
			{Key: "region", Label: "Region", Type: FieldText, Optional: true, Placeholder: "cn-south-1", Validate: validateName},
		},
		Connect: func(v Values, _ *http.Client) (Provider, error) {
			return &huaweicloud.Provider{AccessKeyId: v["access_key_id"], SecretAccessKey: v["secret_access_key"],
				RegionId: v["region"]}, nil
		},
	})
}

func validateOCID(s string) error {
	if !strings.HasPrefix(s, "ocid1.") || validateName(s) != nil {
		return apimsg.New("dns_value_ocid", "{field} must be an OCID such as ocid1.user.oc1..aaaa")
	}
	return nil
}

func validatePEM(s string) error {
	if !strings.HasPrefix(strings.TrimSpace(s), "-----BEGIN ") {
		return apimsg.New("dns_value_pem", "{field} must be a PEM key, starting with -----BEGIN")
	}
	return nil
}
