package mcp

import (
	"encoding/json"
	"fmt"

	mcpsdk "github.com/mark3labs/mcp-go/mcp"
)

func optionalUint(req mcpsdk.CallToolRequest, key string) (*uint, error) {
	args := req.GetArguments()
	if args == nil {
		return nil, nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil, nil
	}
	n, err := toUint(raw)
	if err != nil {
		return nil, fmt.Errorf("无效的 %s: %w", key, err)
	}
	if n == 0 {
		return nil, nil
	}
	return &n, nil
}

func requireUint(req mcpsdk.CallToolRequest, key string) (uint, error) {
	n, err := optionalUint(req, key)
	if err != nil {
		return 0, err
	}
	if n == nil || *n == 0 {
		return 0, fmt.Errorf("缺少 %s", key)
	}
	return *n, nil
}

func uintArg(req mcpsdk.CallToolRequest, key string, def uint) uint {
	n, err := optionalUint(req, key)
	if err != nil || n == nil {
		return def
	}
	return *n
}

func toUint(v any) (uint, error) {
	switch n := v.(type) {
	case float64:
		if n < 0 || n != float64(uint64(n)) {
			return 0, fmt.Errorf("不是非负整数")
		}
		return uint(n), nil
	case float32:
		if n < 0 || n != float32(uint64(n)) {
			return 0, fmt.Errorf("不是非负整数")
		}
		return uint(n), nil
	case int:
		if n < 0 {
			return 0, fmt.Errorf("不是非负整数")
		}
		return uint(n), nil
	case int64:
		if n < 0 {
			return 0, fmt.Errorf("不是非负整数")
		}
		return uint(n), nil
	case json.Number:
		u, err := n.Int64()
		if err != nil || u < 0 {
			return 0, fmt.Errorf("不是非负整数")
		}
		return uint(u), nil
	case string:
		var u uint64
		if _, err := fmt.Sscanf(n, "%d", &u); err != nil {
			return 0, fmt.Errorf("不是非负整数")
		}
		return uint(u), nil
	default:
		return 0, fmt.Errorf("类型 %T 无效", v)
	}
}

func uintSliceArg(req mcpsdk.CallToolRequest, key string) ([]uint, error) {
	args := req.GetArguments()
	if args == nil {
		return nil, nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s 应为数组", key)
	}
	out := make([]uint, 0, len(arr))
	for i, item := range arr {
		n, err := toUint(item)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", key, i, err)
		}
		if n > 0 {
			out = append(out, n)
		}
	}
	return out, nil
}
