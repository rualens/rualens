package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/libdns/cloudflare"
	"github.com/libdns/libdns"
)

func init() {
	Register(Kind{
		ID: "cloudflare", Name: "Cloudflare", Group: GroupManaged, ListsZones: true,
		Fields: []Field{{
			Key: "api_token", Label: "API token", Type: FieldPassword, Secret: true,
			Help: "An API token with the Zone:Read and DNS:Edit permissions, for all zones or the zones of your domains.",
		}},
		Connect: func(v Values, client *http.Client) (Provider, error) {
			return &cloudflareProvider{Provider: &cloudflare.Provider{APIToken: v["api_token"], HTTPClient: client},
				token: v["api_token"], client: client}, nil
		},
	})
}

// cloudflareAPI is the base URL of the Cloudflare API; tests replace it.
var cloudflareAPI = "https://api.cloudflare.com/client/v4"

// cloudflareProvider lists zones across pages, which the libdns module does
// not: it reads only the first 20.
type cloudflareProvider struct {
	*cloudflare.Provider
	token  string
	client *http.Client
}

func (p *cloudflareProvider) ListZones(ctx context.Context) ([]libdns.Zone, error) {
	var zones []libdns.Zone
	for page := 1; ; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			cloudflareAPI+"/zones?"+url.Values{"per_page": {"50"}, "page": {strconv.Itoa(page)}}.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+p.token)
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		var body struct {
			Success bool `json:"success"`
			Errors  []struct {
				Message string `json:"message"`
			} `json:"errors"`
			Result []struct {
				Name string `json:"name"`
			} `json:"result"`
			ResultInfo struct {
				TotalPages int `json:"total_pages"`
			} `json:"result_info"`
		}
		err = json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 8<<20)).Decode(&body)
		resp.Body.Close()
		switch {
		case err != nil:
			return nil, fmt.Errorf("cloudflare: %s: %w", resp.Status, err)
		case !body.Success && len(body.Errors) > 0:
			return nil, fmt.Errorf("cloudflare: %s", body.Errors[0].Message)
		case !body.Success || resp.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("cloudflare: %s", resp.Status)
		}
		for _, z := range body.Result {
			zones = append(zones, libdns.Zone{Name: z.Name + "."})
		}
		if page >= body.ResultInfo.TotalPages {
			return zones, nil
		}
	}
}
