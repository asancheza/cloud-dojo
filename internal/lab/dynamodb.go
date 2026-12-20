package lab

import (
	"encoding/base64"
	"encoding/json"
	"math/big"
	"sort"
	"strings"
)

func scalar(v any, kind string) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return "", false
	}
	s, ok := m[kind].(string)
	if !ok || s == "" {
		return "", false
	}
	switch kind {
	case "S":
		return s, true
	case "N":
		n, ok := new(big.Rat).SetString(s)
		if !ok || strings.Contains(s, "/") {
			return "", false
		}
		return n.RatString(), true
	case "B":
		b, err := base64.StdEncoding.DecodeString(s)
		return string(b), err == nil
	}
	return "", false
}

func itemKey(table *Table, item Params) (string, error) {
	values := []string{}
	for _, k := range table.Schema {
		value, ok := scalar(item[k.Name], table.Attributes[k.Name])
		if !ok {
			return "", invalid("Missing key or incorrect type: " + k.Name)
		}
		values = append(values, value)
	}
	b, _ := json.Marshal(values)
	return string(b), nil
}

func validateAttribute(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return false
	}
	for kind, value := range m {
		switch kind {
		case "S":
			_, ok := value.(string)
			return ok
		case "N", "B":
			_, ok := scalar(v, kind)
			return ok
		case "BOOL":
			_, ok := value.(bool)
			return ok
		case "NULL":
			b, ok := value.(bool)
			return ok && b
		case "M":
			children, ok := value.(map[string]any)
			if !ok {
				return false
			}
			for _, child := range children {
				if !validateAttribute(child) {
					return false
				}
			}
			return true
		case "L":
			children, ok := value.([]any)
			if !ok {
				return false
			}
			for _, child := range children {
				if !validateAttribute(child) {
					return false
				}
			}
			return true
		}
	}
	return false
}

func tableDescription(t *Table) map[string]any {
	defs := []map[string]string{}
	for _, k := range t.Schema {
		defs = append(defs, map[string]string{"AttributeName": k.Name, "AttributeType": t.Attributes[k.Name]})
	}
	return map[string]any{
		"TableName": t.Name, "TableArn": arn("dynamodb", "table/"+t.Name), "TableStatus": "ACTIVE",
		"KeySchema": t.Schema, "AttributeDefinitions": defs, "ItemCount": len(t.Items),
		"BillingModeSummary": map[string]string{"BillingMode": "PAY_PER_REQUEST"},
	}
}

func dynamoAction(st *State, action string, p Params) (any, error) {
	allowed := map[string][]string{
		"CreateTable": {"TableName", "KeySchema", "AttributeDefinitions", "BillingMode"},
		"ListTables":  {}, "DescribeTable": {"TableName"}, "DeleteTable": {"TableName"},
		"PutItem":    {"TableName", "Item", "ReturnValues"},
		"GetItem":    {"TableName", "Key", "ConsistentRead"},
		"DeleteItem": {"TableName", "Key", "ReturnValues"},
		"Scan":       {"TableName", "ConsistentRead"},
	}
	keys, ok := allowed[action]
	if !ok {
		return nil, unsupported(action)
	}
	if err := only(p, keys...); err != nil {
		return nil, err
	}
	name := text(p, "TableName")
	if action == "ListTables" {
		names := make([]string, 0, len(st.Tables))
		for n := range st.Tables {
			names = append(names, n)
		}
		sort.Strings(names)
		return map[string]any{"TableNames": names}, nil
	}
	if action == "CreateTable" {
		if !resourceName.MatchString(name) || len(name) < 3 {
			return nil, invalid("TableName: use 3-80 letters, numbers, hyphens or underscores")
		}
		if _, exists := st.Tables[name]; exists {
			return nil, &APIError{"ResourceInUseException", "The table already exists", 400}
		}
		if text(p, "BillingMode") != "PAY_PER_REQUEST" {
			return nil, unsupported("only BillingMode=PAY_PER_REQUEST")
		}
		b, _ := json.Marshal(p["KeySchema"])
		var schema []Key
		if json.Unmarshal(b, &schema) != nil || len(schema) < 1 || len(schema) > 2 {
			return nil, invalid("KeySchema requires HASH and optionally RANGE")
		}
		sort.Slice(schema, func(i, j int) bool { return schema[i].Type < schema[j].Type })
		if schema[0].Type != "HASH" || schema[0].Name == "" ||
			(len(schema) == 2 && (schema[1].Type != "RANGE" || schema[1].Name == "" || schema[1].Name == schema[0].Name)) {
			return nil, invalid("KeySchema requires one HASH and optionally a distinct RANGE")
		}
		definitions, ok := p["AttributeDefinitions"].([]any)
		if !ok || len(definitions) != len(schema) {
			return nil, invalid("AttributeDefinitions must describe exactly the keys")
		}
		attrs := map[string]string{}
		for _, raw := range definitions {
			def, ok := raw.(map[string]any)
			if !ok {
				return nil, invalid("Invalid AttributeDefinitions")
			}
			n, typ := text(Params(def), "AttributeName"), text(Params(def), "AttributeType")
			if typ != "S" && typ != "N" && typ != "B" {
				return nil, invalid("AttributeType must be S, N or B")
			}
			attrs[n] = typ
		}
		for _, k := range schema {
			if attrs[k.Name] == "" {
				return nil, invalid("Missing AttributeDefinition for " + k.Name)
			}
		}
		table := &Table{Name: name, Schema: schema, Attributes: attrs, Items: map[string]map[string]any{}}
		st.Tables[name] = table
		return map[string]any{"TableDescription": tableDescription(table)}, nil
	}
	table, ok := st.Tables[name]
	if !ok {
		return nil, missing("Table", name)
	}
	switch action {
	case "DescribeTable":
		return map[string]any{"Table": tableDescription(table)}, nil
	case "DeleteTable":
		delete(st.Tables, name)
		return map[string]any{"TableDescription": tableDescription(table)}, nil
	case "PutItem", "GetItem", "DeleteItem":
		item := obj(p, "Key")
		if action == "PutItem" {
			item = obj(p, "Item")
			for _, v := range item {
				if !validateAttribute(v) {
					return nil, invalid("Invalid AttributeValue; supported types: S, N, B, BOOL, NULL, M and L")
				}
			}
		} else if len(item) != len(table.Schema) {
			return nil, invalid("Key must contain exactly the table keys")
		}
		key, err := itemKey(table, item)
		if err != nil {
			return nil, err
		}
		old, exists := table.Items[key]
		if action == "GetItem" {
			if !exists {
				return map[string]any{}, nil
			}
			return map[string]any{"Item": old}, nil
		}
		if rv := text(p, "ReturnValues"); rv != "" && rv != "NONE" && rv != "ALL_OLD" {
			return nil, unsupported("ReturnValues=" + rv)
		}
		if action == "PutItem" {
			table.Items[key] = map[string]any(item)
		} else {
			delete(table.Items, key)
		}
		record(st, "dynamodb", action, name)
		if exists && text(p, "ReturnValues") == "ALL_OLD" {
			return map[string]any{"Attributes": old}, nil
		}
		return map[string]any{}, nil
	case "Scan":
		items := []map[string]any{}
		keys := make([]string, 0, len(table.Items))
		for k := range table.Items {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			items = append(items, table.Items[k])
		}
		return map[string]any{"Items": items, "Count": len(items), "ScannedCount": len(items)}, nil
	}
	return nil, unsupported(action)
}
