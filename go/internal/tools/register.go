package tools

import "fmt"

func RegisterCoreTools(registry *Registry, toolkit *Toolkit) error {
	nonInteractive := toolkit.NonInteractive
	definitions := []struct {
		meta ToolMeta
		fn   ToolFunc
	}{
		{
			meta: ToolMeta{
				Name: "file_read",
				Description: "读取文件内容，返回带行号的内容以及当前 version 指纹。参数: path(文件路径,必填), " +
					"offset(起始行号,0起,默认0), limit(返回行数,默认最多1000)。" +
					"[不适用] 搜索代码内容(用grep_search), 读取知识库文档(用kb_search)。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":   map[string]any{"type": "string", "description": "文件路径（相对于工作目录）"},
						"offset": map[string]any{"type": "integer", "description": "起始行号 (0-indexed)", "default": 0},
						"limit":  map[string]any{"type": "integer", "description": "返回行数上限", "default": 500},
					},
					"required": []any{"path"},
				},
				RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 30,
				AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
				Enabled: true, Recoverable: true, ConcurrencySafe: true, ReadOnly: true,
			},
			fn: toolkit.FileRead,
		},
		{
			meta: ToolMeta{
				Name: "file_list",
				Description: "列出目录内容。参数: path(目录路径,默认当前目录), pattern(glob过滤,如 '*.py')。" +
					"[不适用] 搜索文件内容(用grep_search)。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":    map[string]any{"type": "string", "description": "目录路径（相对于工作目录）", "default": "."},
						"pattern": map[string]any{"type": "string", "description": "glob 过滤模式 (如 *.py, test_*)", "default": nil},
					},
					"required": []any{},
				},
				RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 20,
				AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
				Enabled: true, Recoverable: true, ConcurrencySafe: true, ReadOnly: true,
			},
			fn: toolkit.FileList,
		},
		{
			meta: ToolMeta{
				Name: "file_write",
				Description: "写入/创建文件。参数: path(文件路径), content(文件内容), " +
					"mode(create=创建新文件/overwrite=覆盖已有文件/append=追加), " +
					"expected_version(可选，来自 file_read 的 version，用于写前版本校验)。" +
					"覆盖已有文件时需要确认。" +
					"[不适用] 执行命令(用shell_exec)。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":    map[string]any{"type": "string", "description": "文件路径（相对于工作目录）"},
						"content": map[string]any{"type": "string", "description": "要写入的文件内容"},
						"mode": map[string]any{
							"type": "string", "enum": []any{"create", "overwrite", "append"},
							"description": "写入模式: create=新建, overwrite=覆盖, append=追加", "default": "create",
						},
						"expected_version": map[string]any{
							"type": "string", "description": "可选文件版本指纹，来自 file_read 的 version，用于写前冲突检测", "default": nil,
						},
					},
					"required": []any{"path", "content"},
				},
				RiskLevel: RiskMedium, RequireHITL: !nonInteractive, TimeoutSec: 10, RateLimitPerMin: 20,
				AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
				Enabled: true, Recoverable: true,
			},
			fn: toolkit.FileWrite,
		},
		{
			meta: ToolMeta{
				Name: "grep_search",
				Description: "使用 ripgrep 在项目中搜索文本。默认字面量匹配（非正则），" +
					"直接搜函数名、类名、导入、错误消息等即可，无需转义。" +
					"参数: pattern(搜索文本,必填), " +
					"path(搜索目录,默认当前目录), " +
					"glob(文件过滤,如 '*.py' 或 '**/*.py', 默认 '*'), " +
					"max_results(最大结果数,1-50,默认10), " +
					"literal(字面量匹配,默认true; 设为false启用正则)。" +
					"[不适用] 搜索知识库文档(用kb_search), 搜索网页(用web_search)。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"pattern": map[string]any{"type": "string", "description": "搜索文本（默认字面量匹配）"},
						"path":    map[string]any{"type": "string", "description": "搜索目录", "default": "."},
						"glob": map[string]any{
							"type": "string",
							"description": "文件过滤模式。支持: *.py (所有py文件), **/*.py (同*.py), " +
								"test_* (所有test_开头的文件), **/test_* (同test_*), " +
								"[abc].py (字符类), [!abc].py (排除字符类)",
							"default": "*",
						},
						"max_results": map[string]any{"type": "integer", "description": "最大结果数 (1-50)", "default": 10},
						"literal":     map[string]any{"type": "boolean", "description": "字面量匹配 (默认true)。设为false启用正则", "default": true},
					},
					"required": []any{"pattern"},
				},
				RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 20,
				AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
				Enabled: true, Recoverable: true, ConcurrencySafe: true, ReadOnly: true,
			},
			fn: toolkit.GrepSearch,
		},
		{
			meta: ToolMeta{
				Name: "shell_exec",
				Description: "执行控制台命令（当前系统: " + ShellOSInfo() + "）。参数: command(命令字符串,必填), " +
					"cwd(工作目录,可选,默认项目根目录), timeout(超时秒数,默认30)。" +
					"可直接运行Python代码(如 python script.py / python -c)。" +
					"[!] 此工具需要用户确认才能执行，同时受安全黑名单保护。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"command": map[string]any{"type": "string", "description": "要执行的 shell 命令"},
						"cwd":     map[string]any{"type": "string", "description": "工作目录（相对于项目根目录）", "default": nil},
						"timeout": map[string]any{"type": "integer", "description": "超时秒数 (默认 30)", "default": 30},
					},
					"required": []any{"command"},
				},
				RiskLevel: RiskHigh, RequireHITL: !nonInteractive, TimeoutSec: 60,
				AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
				Enabled: true,
			},
			fn: toolkit.ShellExec,
		},
	}
	for _, definition := range definitions {
		if err := registry.Register(definition.meta, definition.fn); err != nil {
			return err
		}
	}
	if toolkit.RAG != nil {
		if err := registry.Register(ToolMeta{
			Name: "kb_search",
			Description: "检索本地知识库文档，返回带引用的相关片段。参数: query(搜索词,必填), " +
				"namespace(命名空间,默认 default), top_k(返回条数,默认5), view(section=按章节扩展/chunk=仅块), " +
				"source(按来源过滤), file_format(按格式过滤), section_title(按章节标题过滤), page_number(按页码过滤), " +
				"block_type(paragraph/list/heading/code), has_code(仅含代码), has_list(仅含列表), heading_depth(标题层级)。",
			ParamSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":         map[string]any{"type": "string"},
					"namespace":     map[string]any{"type": "string", "default": "default"},
					"top_k":         map[string]any{"type": "integer", "default": 5},
					"view":          map[string]any{"type": "string", "enum": []any{"section", "chunk"}, "default": "section"},
					"source":        map[string]any{"type": "string"},
					"file_format":   map[string]any{"type": "string"},
					"section_title": map[string]any{"type": "string"},
					"page_number":   map[string]any{"type": "integer"},
					"block_type":    map[string]any{"type": "string"},
					"has_code":      map[string]any{"type": "boolean"},
					"has_list":      map[string]any{"type": "boolean"},
					"heading_depth": map[string]any{"type": "integer"},
				},
				"required": []any{"query"},
			},
			RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 20, AuditEnabled: true,
			SourceType: "builtin", SourceID: "builtin", Enabled: true,
			ConcurrencySafe: true, ReadOnly: true,
		}, toolkit.KBSearch); err != nil {
			return err
		}
	}
	if toolkit.Memory != nil {
		memoryDefinitions := []struct {
			meta ToolMeta
			fn   ToolFunc
		}{
			{
				meta: ToolMeta{
					Name: "history_search",
					Description: "检索已折叠归档的早期对话原文（上下文中出现[历史索引目录]时，" +
						"用于取回错误码/ID/路径/配置值/人名/日期等被折叠的具体细节）。" +
						"[不适用] 检索长期记忆偏好(用memory_search), 搜索代码文件(用grep_search)。",
					ParamSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"query":       map[string]any{"type": "string"},
							"max_results": map[string]any{"type": "integer", "default": 5},
						},
						"required": []any{"query"},
					},
					RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 15, AuditEnabled: true,
					SourceType: "builtin", SourceID: "builtin", Enabled: true,
					ConcurrencySafe: true, ReadOnly: true,
				},
				fn: toolkit.HistorySearch,
			},
			{
				meta: ToolMeta{
					Name: "memory_search",
					Description: "检索长期记忆中的用户偏好、历史事实和结论，参数为搜索关键词。" +
						"[不适用] 搜索代码文件(用grep_search), 搜索知识库文档(用kb_search)。",
					ParamSchema: map[string]any{
						"type":       "object",
						"properties": map[string]any{"query": map[string]any{"type": "string"}},
						"required":   []any{"query"},
					},
					RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 10, AuditEnabled: true,
					SourceType: "builtin", SourceID: "builtin", Enabled: true,
					ConcurrencySafe: true, ReadOnly: true,
				},
				fn: toolkit.MemorySearch,
			},
			{
				meta: ToolMeta{
					Name: "memory_save",
					Description: "主动保存重要信息。用户个人信息/偏好用默认 scope=user 存入全局长期记忆；" +
						"项目级知识(构建命令/约定/决策理由/踩坑)用 scope=project 写入当前项目 .agentnexus/ 纯文本文件。" +
						"[不适用] 写入普通文件(用file_write)。",
					ParamSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"content":    map[string]any{"type": "string"},
							"category":   map[string]any{"type": "string", "default": "entity_fact"},
							"importance": map[string]any{"type": "number", "default": 0.7},
							"scope":      map[string]any{"type": "string", "enum": []any{"user", "project"}, "default": "user"},
							"kind":       map[string]any{"type": "string", "enum": []any{"memo", "decision", "lesson", "log"}, "default": "memo"},
							"tags":       map[string]any{"type": "string", "default": ""},
						},
						"required": []any{"content"},
					},
					RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 10, AuditEnabled: true,
					SourceType: "builtin", SourceID: "builtin", Enabled: true,
				},
				fn: toolkit.MemorySave,
			},
			{
				meta: ToolMeta{
					Name: "memory_project_status",
					Description: "查看当前项目的项目级记忆(.agentnexus/ 目录)的索引和当前状态。" +
						"[不适用] 搜索记忆内容(用memory_search), 写入记忆(用memory_save)。",
					ParamSchema: map[string]any{"type": "object", "properties": map[string]any{}},
					RiskLevel:   RiskLow, TimeoutSec: 30, RateLimitPerMin: 10, AuditEnabled: true,
					SourceType: "builtin", SourceID: "builtin", Enabled: true,
					ConcurrencySafe: true, ReadOnly: true,
				},
				fn: toolkit.MemoryProjectStatus,
			},
		}
		for _, definition := range memoryDefinitions {
			if err := registry.Register(definition.meta, definition.fn); err != nil {
				return err
			}
		}
	}
	if toolkit.Todo != nil {
		list := toolkit.Todo
		todoDefinitions := []struct {
			meta ToolMeta
			fn   ToolFunc
		}{
			{
				meta: ToolMeta{
					Name: "todo_add",
					Description: "将复杂任务分解为子任务并添加到清单。当判断任务需要2步以上完成时，必须先调用此工具。" +
						"[不适用] 管理文件(用file_write)。",
					ParamSchema: map[string]any{
						"type":       "object",
						"properties": map[string]any{"description": map[string]any{"type": "string"}},
						"required":   []any{"description"},
					},
					RiskLevel: RiskLow, TimeoutSec: 30, AuditEnabled: true,
					SourceType: "builtin", SourceID: "builtin", Enabled: true,
				},
				fn: func(params map[string]any) (any, error) {
					description, _ := params["description"].(string)
					item := list.Add(description)
					return fmt.Sprintf("Added todo #%d: %s", item.ID, item.Description), nil
				},
			},
			{
				meta: ToolMeta{
					Name:        "todo_update",
					Description: "更新任务状态。开始执行时标记 in_progress，完成后立即标记 done。不要等到所有任务都完成才更新。",
					ParamSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"item_id": map[string]any{"type": "integer"},
							"status":  map[string]any{"type": "string", "enum": []any{"pending", "in_progress", "done"}},
						},
						"required": []any{"item_id", "status"},
					},
					RiskLevel: RiskLow, TimeoutSec: 30, AuditEnabled: true,
					SourceType: "builtin", SourceID: "builtin", Enabled: true,
				},
				fn: func(params map[string]any) (any, error) {
					itemID, _ := optionalInt(params, "item_id")
					status, _ := params["status"].(string)
					item, err := list.Update(itemID, status)
					if err != nil {
						return nil, err
					}
					return fmt.Sprintf("Updated todo #%d: %s", item.ID, item.Status), nil
				},
			},
			{
				meta: ToolMeta{
					Name: "todo_list", Description: "查看当前任务清单的完整状态。",
					ParamSchema: map[string]any{"type": "object", "properties": map[string]any{}},
					RiskLevel:   RiskLow, TimeoutSec: 30, AuditEnabled: true,
					SourceType: "builtin", SourceID: "builtin", Enabled: true,
					ConcurrencySafe: true, ReadOnly: true,
				},
				fn: func(map[string]any) (any, error) { return list.Format(), nil },
			},
		}
		for _, definition := range todoDefinitions {
			if err := registry.Register(definition.meta, definition.fn); err != nil {
				return err
			}
		}
	}
	return nil
}
