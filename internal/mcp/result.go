package mcp

import (
	"encoding/json"
	"fmt"

	mcpsdk "github.com/mark3labs/mcp-go/mcp"
)

func jsonResult(v any) (*mcpsdk.CallToolResult, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return mcpsdk.NewToolResultError(fmt.Sprintf("序列化结果失败: %v", err)), nil
	}
	return mcpsdk.NewToolResultText(string(b)), nil
}

func toolError(err error) (*mcpsdk.CallToolResult, error) {
	if err == nil {
		return mcpsdk.NewToolResultError("unknown error"), nil
	}
	return mcpsdk.NewToolResultError(err.Error()), nil
}

func toolErrorf(format string, args ...any) (*mcpsdk.CallToolResult, error) {
	return mcpsdk.NewToolResultError(fmt.Sprintf(format, args...)), nil
}
