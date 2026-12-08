package dnsprovider

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	r53 "github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/libdns/libdns"
	"github.com/libdns/route53"
)

func init() {
	Register(Kind{
		ID: "route53", Name: "Amazon Route 53", Group: GroupCloud, ListsZones: true,
		Fields: []Field{
			{Key: "access_key_id", Label: "Access key ID", Type: FieldText, Placeholder: "AKIA…",
				Help: "The access key of an IAM user allowed route53:ListHostedZones, route53:ListResourceRecordSets and route53:ChangeResourceRecordSets."},
			{Key: "secret_access_key", Label: "Secret access key", Type: FieldPassword, Secret: true},
		},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return &route53Provider{keyID: v["access_key_id"], secret: v["secret_access_key"], client: client,
				api: r53.New(r53.Options{
					// Route 53 is a global service, served from us-east-1.
					Region:      "us-east-1",
					Credentials: credentials.NewStaticCredentialsProvider(v["access_key_id"], v["secret_access_key"], ""),
					HTTPClient:  client,
				})}, nil
		},
	})
}

// route53Provider resolves zones to the ids of public hosted zones, so that a
// private zone of the same name is never changed, and lists them, which the
// libdns module does not.
type route53Provider struct {
	keyID, secret string
	client        *http.Client
	api           *r53.Client

	mu    sync.Mutex
	ids   map[string]string // zone name with final dot → hosted zone id
	zones map[string]*route53.Provider
}

func (p *route53Provider) publicZones(ctx context.Context) (map[string]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids != nil {
		return p.ids, nil
	}
	ids := map[string]string{}
	pages := r53.NewListHostedZonesPaginator(p.api, &r53.ListHostedZonesInput{})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("route 53: %w", err)
		}
		for _, z := range page.HostedZones {
			if z.Config != nil && z.Config.PrivateZone {
				continue
			}
			ids[strings.ToLower(aws.ToString(z.Name))] = strings.TrimPrefix(aws.ToString(z.Id), "/hostedzone/")
		}
	}
	p.ids = ids
	return ids, nil
}

func (p *route53Provider) ListZones(ctx context.Context) ([]libdns.Zone, error) {
	ids, err := p.publicZones(ctx)
	if err != nil {
		return nil, err
	}
	zones := make([]libdns.Zone, 0, len(ids))
	for name := range ids {
		zones = append(zones, libdns.Zone{Name: name})
	}
	return zones, nil
}

// zone returns the libdns provider of one hosted zone. It is given the
// credentials and the region, so it never reads the AWS configuration of
// the server.
func (p *route53Provider) zone(ctx context.Context, zone string) (*route53.Provider, error) {
	ids, err := p.publicZones(ctx)
	if err != nil {
		return nil, err
	}
	zone = strings.ToLower(zone)
	id, ok := ids[zone]
	if !ok {
		return nil, fmt.Errorf("route 53: no public hosted zone %s", strings.TrimSuffix(zone, "."))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.zones == nil {
		p.zones = map[string]*route53.Provider{}
	}
	if z := p.zones[id]; z != nil {
		return z, nil
	}
	z := &route53.Provider{Region: "us-east-1", AccessKeyId: p.keyID, SecretAccessKey: p.secret, HostedZoneID: id,
		WaitForRoute53Sync: false}
	p.zones[id] = z
	return z, nil
}

func (p *route53Provider) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	z, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}
	return z.GetRecords(ctx, zone)
}

func (p *route53Provider) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	z, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}
	return z.AppendRecords(ctx, zone, recs)
}

func (p *route53Provider) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	z, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}
	return z.DeleteRecords(ctx, zone, recs)
}
