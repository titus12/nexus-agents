package knowledgesync

import (
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type profileNodeIssues struct {
	unknown    []string
	typeErrors []string
}

func inspectProfileDocument(data []byte) profileNodeIssues {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return profileNodeIssues{}
	}
	var issues profileNodeIssues
	if len(document.Content) == 0 {
		return issues
	}
	inspectProfileNode(document.Content[0], reflect.TypeOf(Profile{}), "", &issues)
	return issues
}

func inspectProfileNode(node *yaml.Node, typ reflect.Type, path string, issues *profileNodeIssues) {
	if node == nil {
		return
	}
	if node.Kind == yaml.DocumentNode {
		for _, child := range node.Content {
			inspectProfileNode(child, typ, path, issues)
		}
		return
	}
	if node.Kind == yaml.AliasNode {
		inspectProfileNode(node.Alias, typ, path, issues)
		return
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}

	switch node.Kind {
	case yaml.MappingNode:
		switch typ.Kind() {
		case reflect.Struct:
			fields := yamlProfileFields(typ)
			for index := 0; index+1 < len(node.Content); index += 2 {
				key := node.Content[index].Value
				childPath := joinProfilePath(path, key)
				field, ok := fields[key]
				if !ok {
					issues.unknown = append(issues.unknown, childPath)
					continue
				}
				inspectProfileNode(node.Content[index+1], field.Type, childPath, issues)
			}
		case reflect.Map:
			for index := 0; index+1 < len(node.Content); index += 2 {
				childPath := joinProfilePath(path, node.Content[index].Value)
				inspectProfileNode(node.Content[index+1], typ.Elem(), childPath, issues)
			}
		default:
			issues.typeErrors = append(issues.typeErrors, fmt.Sprintf("%s: cannot unmarshal mapping into %s", profilePathLabel(path), typ.Kind()))
		}
	case yaml.SequenceNode:
		if typ.Kind() != reflect.Slice && typ.Kind() != reflect.Array {
			issues.typeErrors = append(issues.typeErrors, fmt.Sprintf("%s: cannot unmarshal sequence into %s", profilePathLabel(path), typ.Kind()))
			return
		}
		for index, child := range node.Content {
			inspectProfileNode(child, typ.Elem(), fmt.Sprintf("%s[%d]", path, index), issues)
		}
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			return
		}
		if issue := profileScalarIssue(node, typ); issue != "" {
			issues.typeErrors = append(issues.typeErrors, fmt.Sprintf("%s: %s", profilePathLabel(path), issue))
		}
	}
}

func yamlProfileFields(typ reflect.Type) map[string]reflect.StructField {
	fields := map[string]reflect.StructField{}
	for index := 0; index < typ.NumField(); index++ {
		field := typ.Field(index)
		if field.PkgPath != "" {
			continue
		}
		parts := strings.Split(field.Tag.Get("yaml"), ",")
		name := parts[0]
		inline := false
		for _, option := range parts[1:] {
			if option == "inline" {
				inline = true
			}
		}
		if name == "-" {
			continue
		}
		if inline {
			inlineType := field.Type
			for inlineType.Kind() == reflect.Pointer {
				inlineType = inlineType.Elem()
			}
			if inlineType.Kind() == reflect.Struct {
				for key, value := range yamlProfileFields(inlineType) {
					fields[key] = value
				}
			}
			continue
		}
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		fields[name] = field
	}
	return fields
}

func profileScalarIssue(node *yaml.Node, typ reflect.Type) string {
	switch typ.Kind() {
	case reflect.String, reflect.Interface:
		return ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if node.Tag != "!!int" {
			return fmt.Sprintf("cannot unmarshal %s into %s", node.Tag, typ.Kind())
		}
	case reflect.Bool:
		if node.Tag != "!!bool" {
			return fmt.Sprintf("cannot unmarshal %s into %s", node.Tag, typ.Kind())
		}
	case reflect.Float32, reflect.Float64:
		if node.Tag != "!!float" && node.Tag != "!!int" {
			return fmt.Sprintf("cannot unmarshal %s into %s", node.Tag, typ.Kind())
		}
	case reflect.Struct, reflect.Map, reflect.Slice, reflect.Array:
		return fmt.Sprintf("cannot unmarshal scalar %s into %s", node.Tag, typ.Kind())
	}
	return ""
}

func joinProfilePath(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

func profilePathLabel(path string) string {
	if path == "" {
		return "profile"
	}
	return path
}
