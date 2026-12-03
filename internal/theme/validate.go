package theme

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"myblog/internal/version"
)

var (
	slugPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

var optionTypes = map[string]bool{
	"text": true, "textarea": true, "color": true, "select": true,
	"checkbox": true, "image": true, "number": true,
}

func validateManifest(m Manifest, directory string, templates []string) error {
	slug := m.Theme.Slug
	if slug == "" {
		slug = directory
	}
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("theme.slug %q must use lowercase letters, digits, - and _", slug)
	}
	if !versionPattern.MatchString(m.Theme.Version) {
		return fmt.Errorf("theme.version %q must look like 1.2.3", m.Theme.Version)
	}
	if strings.TrimSpace(m.Theme.Name) == "" {
		return fmt.Errorf("theme.name is required")
	}
	if m.Theme.Parent != "" && !slugPattern.MatchString(m.Theme.Parent) {
		return fmt.Errorf("theme.parent %q is not a valid slug", m.Theme.Parent)
	}
	if err := checkRequires(m.Theme.Requires); err != nil {
		return err
	}
	for key, label := range m.Menus {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(label) == "" {
			return fmt.Errorf("menus.%s needs a display name", key)
		}
	}
	for key, label := range m.WidgetAreas {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(label) == "" {
			return fmt.Errorf("widget_areas.%s needs a display name", key)
		}
	}
	for key, option := range m.Options {
		if !optionTypes[option.Type] {
			return fmt.Errorf("options.%s has unknown type %q", key, option.Type)
		}
		if strings.TrimSpace(option.Label) == "" {
			return fmt.Errorf("options.%s needs a label", key)
		}
		if option.Type == "select" {
			if len(option.Choices) == 0 {
				return fmt.Errorf("options.%s select needs choices", key)
			}
			values := make(map[string]bool, len(option.Choices))
			for _, choice := range option.Choices {
				if choice.Value == "" {
					return fmt.Errorf("options.%s has a choice without value", key)
				}
				values[choice.Value] = true
			}
			if value, ok := option.Default.(string); ok && value != "" && !values[value] {
				return fmt.Errorf("options.%s default %q is not one of its choices", key, value)
			}
		}
		if option.Type == "number" && option.Min != nil && option.Max != nil && *option.Min > *option.Max {
			return fmt.Errorf("options.%s min is greater than max", key)
		}
	}
	available := make(map[string]bool, len(templates))
	for _, name := range templates {
		available[strings.TrimPrefix(name, "templates/")] = true
	}
	for key, page := range m.PageTemplates {
		if strings.TrimSpace(page.Name) == "" || strings.TrimSpace(page.File) == "" {
			return fmt.Errorf("page_templates.%s needs name and file", key)
		}
		if !available[page.File] {
			return fmt.Errorf("page_templates.%s file %q is missing from templates/", key, page.File)
		}
	}
	return nil
}

// checkRequires understands ">=x.y.z"; development builds skip the check.
func checkRequires(requires string) error {
	requires = strings.TrimSpace(requires)
	if requires == "" || version.Version == "dev" {
		return nil
	}
	raw := strings.TrimPrefix(requires, ">=")
	raw = strings.TrimSpace(raw)
	if raw == requires || !versionPattern.MatchString(raw) {
		return fmt.Errorf("theme.requires %q must look like >=1.2.3", requires)
	}
	if compareVersion(version.Version, raw) < 0 {
		return fmt.Errorf("theme requires app %s, running %s", raw, version.Version)
	}
	return nil
}

func compareVersion(a, b string) int {
	left := strings.Split(strings.TrimPrefix(a, "v"), ".")
	right := strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x := versionPart(left, i)
		y := versionPart(right, i)
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionPart(parts []string, index int) int {
	if index >= len(parts) {
		return 0
	}
	value, _ := strconv.Atoi(strings.SplitN(parts[index], "-", 2)[0])
	return value
}
