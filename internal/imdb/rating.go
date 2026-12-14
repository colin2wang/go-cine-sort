// Package imdb fetches a title rating for the IMDb ID parsed from Douban.
//
// Primary source is the free, key-less Agregarr IMDb Ratings API
// (https://api.agregarr.org), backed by IMDb's official non-commercial
// dataset. The previous sources are gone: IMDb's own GraphQL endpoint is
// blocked by CloudFront/WAF (HTTP 403) for most networks, and omdbapi.com
// would require registering an API key.
package imdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"go-cine-sort/internal/logging"
	"go-cine-sort/internal/netclient"
)

const (
	defaultAgregarrURL = "https://api.agregarr.org/api/ratings"
	ratingTimeout      = 15 * time.Second
)

var reIMDbID = regexp.MustCompile(`^tt\d+$`)

type Rating struct {
	net *netclient.Client
	log *logging.Logger

	// ratingsURL is an instance field so tests can point it at a local
	// httptest server; production always uses the default.
	ratingsURL string
}

// NewRating builds the rating fetcher backed by the Agregarr API.
func NewRating(net *netclient.Client, log *logging.Logger) *Rating {
	return &Rating{net: net, log: log, ratingsURL: defaultAgregarrURL}
}

// agregarrItem is one element of the API's JSON array response. Rating and
// Votes are pointers because the API returns null for titles it has no data
// for; a nil Rating must never be treated as 0.
type agregarrItem struct {
	ImdbID string   `json:"imdbId"`
	Rating *float64 `json:"rating"`
	Votes  *int     `json:"votes"`
}

// Fetch returns nil (without an error) when the title has no IMDb rating,
// matching the original utils/imdb_rating.py:get_imdb_rating semantics.
func (r *Rating) Fetch(ctx context.Context, imdbID string) (*float64, error) {
	if !reIMDbID.MatchString(imdbID) {
		return nil, fmt.Errorf("无效的 IMDb ID: %q", imdbID)
	}

	params := url.Values{}
	params.Set("id", imdbID)
	target := r.ratingsURL + "?" + params.Encode()

	opts := netclient.Options{
		Timeout: ratingTimeout,
		Purpose: "IMDb 评分（Agregarr）",
	}
	start := time.Now()
	resp, err := r.net.Get(ctx, target, opts)
	if err != nil {
		return nil, fmt.Errorf("Agregarr 评分请求失败: %w", err)
	}
	r.log.Debug("imdb", "%s agregarr 请求耗时 %s 状态 %d", imdbID, time.Since(start).Round(time.Millisecond), resp.StatusCode)

	var items []agregarrItem
	if err := json.Unmarshal(resp.Body, &items); err != nil {
		return nil, fmt.Errorf("Agregarr 响应解析失败: %w", err)
	}
	if len(items) == 0 {
		r.log.Debug("imdb", "%s agregarr 无结果", imdbID)
		return nil, nil
	}
	item := items[0]
	if item.Rating == nil {
		r.log.Debug("imdb", "%s agregarr 无评分数据（rating=null）", imdbID)
		return nil, nil
	}
	value := *item.Rating
	votes := ""
	if item.Votes != nil {
		votes = fmt.Sprintf("%d", *item.Votes)
	}
	r.log.Info("imdb", "%s agregarr 评分 %.1f（%s 票）", imdbID, value, votes)
	return &value, nil
}
