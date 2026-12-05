package reader

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type collectionEntity struct {
	Type  json.RawMessage    `json:"@type"`
	URL   string             `json:"url"`
	Graph []collectionEntity `json:"@graph"`
}

// declaresCollection checks the page's own structured data before article
// extraction, which may pick a fragment of a headline index.
func declaresCollection(doc *html.Node, page *url.URL) bool {
	if page == nil || (page.Scheme != "https" && page.Scheme != "http") {
		return false
	}
	head := find(doc, atom.Head)
	if head == nil {
		return false
	}
	for script := range head.ChildNodes() {
		if script.DataAtom != atom.Script || !strings.EqualFold(strings.TrimSpace(attr(script, "type")), "application/ld+json") {
			continue
		}
		if script.FirstChild == nil || script.FirstChild.Type != html.TextNode {
			continue
		}
		for _, entity := range collectionEntities(strings.TrimSpace(script.FirstChild.Data)) {
			if entity.matches(page) || slices.ContainsFunc(entity.Graph, func(node collectionEntity) bool {
				return node.matches(page)
			}) {
				return true
			}
		}
	}
	return false
}

func collectionEntities(data string) []collectionEntity {
	if strings.HasPrefix(data, "[") {
		var entities []collectionEntity
		if json.Unmarshal([]byte(data), &entities) == nil {
			return entities
		}
		return nil
	}
	var entity collectionEntity
	if json.Unmarshal([]byte(data), &entity) != nil {
		return nil
	}
	return []collectionEntity{entity}
}

func (e collectionEntity) matches(page *url.URL) bool {
	if strings.TrimSpace(e.URL) == "" {
		return false
	}
	u, err := page.Parse(strings.TrimSpace(e.URL))
	if err != nil || u.Fragment != "" || u.Scheme != page.Scheme ||
		!strings.EqualFold(u.Host, page.Host) || u.RequestURI() != page.RequestURI() {
		return false
	}
	var types []string
	var typ string
	if json.Unmarshal(e.Type, &typ) == nil {
		types = []string{typ}
	} else if json.Unmarshal(e.Type, &types) != nil {
		return false
	}
	for _, typ := range types {
		switch typ {
		case "CollectionPage", "https://schema.org/CollectionPage", "http://schema.org/CollectionPage":
			return true
		}
	}
	return false
}
