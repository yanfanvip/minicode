package tool

import (
	"context"
	"encoding/json"
	"fmt"
)

// BreakdownTool receives a structured task breakdown from the breakdown agent.
// The LLM calls this tool with properly formatted JSON (guaranteed valid by the
// tool-calling system), eliminating free-text JSON parsing issues.
type BreakdownTool struct{}

func (t BreakdownTool) ID() string { return "submit_task_breakdown" }

func (t BreakdownTool) Description() string {
	return "提交任务分解。在分析计划后，使用此工具提交完整的任务定义 JSON 数组。不要将 JSON 作为自由文本输出——请使用此工具。"
}

func (t BreakdownTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"tasks": {
				"type": "array",
				"description": "用于实现计划的任务定义的有序数组",
				"items": {
					"type": "object",
					"properties": {
						"title": {
							"type": "string",
							"description": "简洁的命令式标题，例如「添加认证中间件」"
						},
						"description": {
							"type": "string",
							"description": "详细的实现说明，引用具体的文件、函数和模式"
						},
						"dependencies": {
							"type": "array",
							"items": { "type": "integer" },
							"maxItems": 1,
							"description": "此任务所依赖的单个任务的基于 0 的索引。最多只允许一个依赖——使用线性链（A→B→C），不要使用扇入（A,B→C）。没有前置任务的任务留空。"
						},
						"effort": {
							"type": "string",
							"enum": ["S", "M", "L", "XL"],
							"description": "预估工作量：S=极小、M=中等、L=大、XL=极大"
						},
						"complexity": {
							"type": "string",
							"enum": ["low", "medium", "high"],
							"description": "实现复杂度"
						},
						"orderIndex": {
							"type": "integer",
							"description": "建议的执行顺序，从 0 开始"
						}
					},
					"required": ["title", "description", "dependencies", "effort", "complexity", "orderIndex"]
				}
			}
		},
		"required": ["tasks"]
	}`)
}

// BreakdownInput matches the tool's parameter schema.
type BreakdownInput struct {
	Tasks []struct {
		Title        string `json:"title"`
		Description  string `json:"description"`
		Dependencies []int  `json:"dependencies"`
		Effort       string `json:"effort"`
		Complexity   string `json:"complexity"`
		OrderIndex   int    `json:"orderIndex"`
	} `json:"tasks"`
}

func (t BreakdownTool) Execute(_ context.Context, args json.RawMessage, _ Context) (Result, error) {
	var input BreakdownInput
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse breakdown input: %w", err)
	}
	if len(input.Tasks) == 0 {
		return Result{}, fmt.Errorf("at least one task is required")
	}
	return Result{
		Title:  fmt.Sprintf("任务分解：%d 个任务", len(input.Tasks)),
		Output: fmt.Sprintf("已提交任务分解，包含 %d 个任务。", len(input.Tasks)),
	}, nil
}
