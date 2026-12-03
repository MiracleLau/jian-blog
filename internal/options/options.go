package options

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"myblog/internal/theme"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var colorPattern = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Store { return &Store{db: db} }

type row struct {
	Theme string
	Key   string
	Value string
}

// Values returns every declared option with stored values applied. Values
// that no longer validate fall back to the theme default.
func (s *Store) Values(ctx context.Context, slug string, defs map[string]theme.Option) (map[string]any, error) {
	var rows []row
	if err := s.db.WithContext(ctx).Table("theme_options").
		Where("theme = ?", slug).Find(&rows).Error; err != nil {
		return nil, err
	}
	stored := make(map[string]string, len(rows))
	for _, item := range rows {
		stored[item.Key] = item.Value
	}
	values := make(map[string]any, len(defs))
	for key, def := range defs {
		raw, ok := stored[key]
		if !ok {
			values[key] = defaultValue(def)
			continue
		}
		value, err := decode(def, raw)
		if err != nil {
			value = defaultValue(def)
		}
		values[key] = value
	}
	return values, nil
}

// Save validates submitted form values, stores them and returns the merged
// option map used by templates.
func (s *Store) Save(ctx context.Context, slug string, defs map[string]theme.Option, form map[string][]string) (map[string]any, error) {
	values := make(map[string]any, len(defs))
	now := time.Now().UTC()
	for key, def := range defs {
		raw := ""
		if list, ok := form[key]; ok && len(list) > 0 {
			raw = list[0]
		}
		value, err := decode(def, raw)
		if err != nil {
			return nil, fmt.Errorf("「%s」：%w", def.Label, err)
		}
		values[key] = value
		encoded := encode(def, value)
		if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "theme"}, {Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
		}).Table("theme_options").Create(map[string]any{
			"theme": slug, "key": key, "value": encoded, "updated_at": now,
		}).Error; err != nil {
			return nil, err
		}
	}
	return values, nil
}

func decode(def theme.Option, raw string) (any, error) {
	switch def.Type {
	case "checkbox":
		return raw != "" && raw != "0" && raw != "false", nil
	case "number":
		if strings.TrimSpace(raw) == "" {
			return defaultValue(def), nil
		}
		number, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, errors.New("需要数字")
		}
		if def.Min != nil && number < *def.Min {
			return nil, fmt.Errorf("不能小于 %v", *def.Min)
		}
		if def.Max != nil && number > *def.Max {
			return nil, fmt.Errorf("不能大于 %v", *def.Max)
		}
		return number, nil
	case "select":
		if raw == "" {
			return defaultValue(def), nil
		}
		for _, choice := range def.Choices {
			if choice.Value == raw {
				return raw, nil
			}
		}
		return nil, errors.New("选项不在允许范围内")
	case "color":
		if raw == "" {
			return "", nil
		}
		if !colorPattern.MatchString(raw) {
			return nil, errors.New("颜色需要写成 #RRGGBB")
		}
		return raw, nil
	case "image":
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return "", nil
		}
		if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") &&
			!(strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//")) {
			return nil, errors.New("图片地址需以 / 或 http(s):// 开头")
		}
		return raw, nil
	case "textarea":
		if len([]rune(raw)) > 20000 {
			return nil, errors.New("文字过长")
		}
		return raw, nil
	default: // text
		if len([]rune(raw)) > 2000 {
			return nil, errors.New("文字过长")
		}
		return raw, nil
	}
}

func encode(def theme.Option, value any) string {
	switch def.Type {
	case "checkbox":
		if checked, _ := value.(bool); checked {
			return "1"
		}
		return ""
	case "number":
		if number, ok := value.(float64); ok {
			return strconv.FormatFloat(number, 'f', -1, 64)
		}
		return ""
	default:
		text, _ := value.(string)
		return text
	}
}

func defaultValue(def theme.Option) any {
	switch def.Type {
	case "checkbox":
		checked, _ := def.Default.(bool)
		return checked
	case "number":
		switch number := def.Default.(type) {
		case int64:
			return float64(number)
		case float64:
			return number
		}
		return float64(0)
	default:
		text, _ := def.Default.(string)
		return text
	}
}
