package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"

	"github.com/h-tsuboi918/astrolis/schemas"
	"gopkg.in/yaml.v3"
)

const MaxImportBytes = 5 << 20

var ErrImportSize = errors.New("インポートは 5 MiB 以下にしてください")

type schema struct {
	Ref                  string `json:"$ref"`
	Type                 string
	Const                string
	Enum                 []string
	Pattern              string
	Required             []string
	Properties           map[string]*schema
	AdditionalProperties *bool
	Items                *schema
	MinItems             *int
	Minimum              *int
	Maximum              *int
	AnyOf                []*schema
	OneOf                []*schema
	Not                  *schema
	Defs                 map[string]*schema `json:"$defs"`
}

var topologySchema = func() *schema {
	var document schema
	if json.Unmarshal(schemas.Topology, &document) != nil {
		panic("トポロジースキーマを読み込めません")
	}
	return &document
}()

var logicalKeyPattern = regexp.MustCompile(topologySchema.Defs["logicalKey"].Pattern)

func Decode(r io.Reader) (*Snapshot, error) {
	limited := &io.LimitedReader{R: r, N: MaxImportBytes + 1}
	decoder := yaml.NewDecoder(limited)
	var document yaml.Node
	err := decoder.Decode(&document)
	if limited.N == 0 {
		return nil, ErrImportSize
	}
	if err != nil {
		return nil, errors.New("構成 YAML を読み取れません")
	}
	var extra yaml.Node
	err = decoder.Decode(&extra)
	if limited.N == 0 {
		return nil, ErrImportSize
	}
	if !errors.Is(err, io.EOF) {
		return nil, errors.New("構成 YAML は単一ドキュメントで指定してください")
	}
	if hasAlias(&document) {
		return nil, errors.New("構成 YAML ではエイリアスを使用できません")
	}
	var value any
	if document.Decode(&value) != nil {
		return nil, errors.New("構成 YAML を読み取れません")
	}
	if err := topologySchema.validate(value, "構成"); err != nil {
		return nil, err
	}
	var snapshot Snapshot
	if document.Decode(&snapshot) != nil {
		return nil, errors.New("構成の値を読み取れません")
	}
	if snapshot.Metadata.Name == "" {
		return nil, errors.New("構成名を指定してください")
	}
	return &snapshot, nil
}

func hasAlias(n *yaml.Node) bool {
	if n.Kind == yaml.AliasNode {
		return true
	}
	for _, child := range n.Content {
		if hasAlias(child) {
			return true
		}
	}
	return false
}

func (s *schema) validate(value any, path string) error {
	invalid := func() error { return fmt.Errorf("%s の値がスキーマに適合しません", path) }
	switch s.Ref {
	case "#/$defs/ip":
		if ip, err := netip.ParseAddr(stringValue(value)); err != nil || ip.Zone() != "" {
			return invalid()
		}
	case "#/$defs/cidr":
		if _, err := netip.ParsePrefix(stringValue(value)); err != nil {
			return invalid()
		}
	case "#/$defs/logicalKey":
		if !logicalKeyPattern.MatchString(stringValue(value)) {
			return invalid()
		}
	case "#/$defs/portRange":
		return topologySchema.Defs["portRange"].validate(value, path)
	default:
		if s.Ref != "" {
			return topologySchema.Defs[s.Ref[len("#/$defs/"):]].validate(value, path)
		}
	}
	schemaType := s.Type
	if schemaType == "" && len(s.Required) != 0 {
		schemaType = "object"
	}
	switch schemaType {
	case "object":
		fields, ok := value.(map[string]any)
		if !ok {
			return invalid()
		}
		for _, name := range s.Required {
			if _, exists := fields[name]; !exists {
				return fmt.Errorf("%s.%s が必要です", path, name)
			}
		}
		for name, item := range fields {
			if property := s.Properties[name]; property != nil {
				if err := property.validate(item, path+"."+name); err != nil {
					return err
				}
			} else if s.AdditionalProperties != nil && !*s.AdditionalProperties {
				return fmt.Errorf("%s に未定義の項目があります", path)
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok || s.MinItems != nil && len(items) < *s.MinItems {
			return invalid()
		}
		for i, item := range items {
			if err := s.Items.validate(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "string":
		if _, ok := value.(string); !ok {
			return invalid()
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return invalid()
		}
	case "integer":
		n, ok := value.(int)
		if !ok || s.Minimum != nil && n < *s.Minimum || s.Maximum != nil && n > *s.Maximum {
			return invalid()
		}
	}
	if s.Const != "" && stringValue(value) != s.Const {
		return invalid()
	}
	if len(s.Enum) != 0 {
		match := false
		for _, item := range s.Enum {
			match = match || stringValue(value) == item
		}
		if !match {
			return invalid()
		}
	}
	if s.Not != nil && s.Not.validate(value, path) == nil {
		return invalid()
	}
	if len(s.AnyOf) > 0 && countMatches(s.AnyOf, value, path) == 0 {
		return invalid()
	}
	if len(s.OneOf) > 0 && countMatches(s.OneOf, value, path) != 1 {
		return invalid()
	}
	return nil
}

func stringValue(v any) string {
	value, _ := v.(string)
	return value
}

func countMatches(schemas []*schema, value any, path string) int {
	count := 0
	for _, s := range schemas {
		if s.validate(value, path) == nil {
			count++
		}
	}
	return count
}

func (s *Snapshot) SetResourceID(collection, key, id string) {
	if s.ResourceIDs == nil {
		s.ResourceIDs = make(map[string]map[string]string)
	}
	if s.ResourceIDs[collection] == nil {
		s.ResourceIDs[collection] = make(map[string]string)
	}
	s.ResourceIDs[collection][key] = id
}

func (s *Snapshot) ResourceID(collection, key string) string {
	if id := s.ResourceIDs[collection][key]; id != "" {
		return id
	}
	return key
}
