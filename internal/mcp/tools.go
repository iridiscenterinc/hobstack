package mcp

import (
	"hobstack/internal/models"
	"hobstack/internal/store"
)

// Tool is a tool's definition as we send it to tools/list.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// effortProp: the optional --effort of a proposed agent (models.Efforts; missing = Claude Code's default).
func effortProp(desc string) map[string]any {
	return map[string]any{"type": "string", "enum": models.Efforts, "description": desc}
}

func schema(required []string, props map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required}
}

// continuesArg: create_task's optional continues argument (work thread, display only)
const continuesArg = "Optional: the task this continues (e.g. T-85), so it is grouped with it on the board"

// goalArg / doneWhenArg: the short summary the user reads at the top of the task (limits in store.CleanBrief)
var goalArg = str("One line: what this task achieves, for the user reading the board (max 120 characters, no file paths unless they are the point)")

var doneWhenArg = map[string]any{
	"type":        "array",
	"items":       map[string]any{"type": "string"},
	"description": "1-5 short checkable statements that are true when the task is done (max 120 characters each), e.g. \"POST /signup writes a contact lead\". Facts to check, not steps.",
}

func str(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

var leadTools = []Tool{
	createTaskTool,
	{
		Name:        "list_tasks",
		Description: "Lists the project's tasks, with status, worker and result.",
		InputSchema: schema([]string{}, map[string]any{
			"status": map[string]any{
				"type":        "string",
				"enum":        []string{"queued", "in_progress", "review", "done", "blocked"},
				"description": "Optional: only tasks with this status",
			},
		}),
	},
	{
		Name:        "accept_task",
		Description: "Accepts a task in Review (or blocked) and moves it to Done.",
		InputSchema: schema([]string{"task"}, map[string]any{
			"task": str("The task, e.g. T-3"),
			"note": str("Optional: a note for the history"),
		}),
	},
	{
		Name:        "send_back",
		Description: "Sends a task in Review back to the worker, with concrete feedback. After 3 send-backs the task becomes blocked and goes to the user (or, in full autonomy, to the root lead).",
		InputSchema: schema([]string{"task", "feedback"}, map[string]any{
			"task":     str("The task, e.g. T-3"),
			"feedback": str("What needs to change, concretely"),
		}),
	},
}

// createTaskTool: one schema for every lead, with or without stages. Claude Code keeps a tool's schema
// from the first time a session loads it and reuses it on --resume, so a schema that changed with the
// project (a stage column added later) never reached a resumed session; the backend refuses a stage
// in a project without stages.
var createTaskTool = Tool{
	Name: "create_task",
	Description: "Creates a new task. Without stage it goes to a worker on your direct team (assignee required), in Queued, and moves through In progress and Review as usual. " +
		"With stage (only in projects with board stages, listed in your turn) it enters that stage: the first free agent in the stage takes it, it moves through the next stages, and after the last stage you decide (accept_task / send_back). " +
		"A stage with no agents only holds the task until the user assigns it: the task is standalone, not your subtask, and your task does not wait for it.",
	InputSchema: schema([]string{"title", "goal", "done_when"}, map[string]any{
		"title":       str("Short, clear title"),
		"goal":        goalArg,
		"done_when":   doneWhenArg,
		"description": str("What needs to be done, acceptance criteria, relevant files"),
		"assignee":    str("The worker's name, exactly as in the team list. Required without stage; with stage optional (an agent from that stage to take it first; empty = the first free agent)"),
		"stage":       str("Optional, only in projects with board stages: the stage the task enters, by name, exactly as in the stages list"),
		"continues":   str(continuesArg),
	}),
}

// startTaskTool: in runs without a task (chat), the agent starts a task for a requested change.
var startTaskTool = Tool{
	Name: "start_task",
	Description: "Starts a new task assigned to you for a change the user asked for in this conversation (for a task that already exists, like T-9, use take_task). Changes are made only in tasks: call it, then stop; the task starts right after this run. " +
		"The task may start in a new session that does not have this conversation, so write a description that stands on its own.",
	InputSchema: schema([]string{"title", "goal", "done_when"}, map[string]any{
		"title":       str("Short, clear title"),
		"goal":        goalArg,
		"done_when":   doneWhenArg,
		"description": str("Everything the task needs, self-contained: what the user asked, the decisions taken, acceptance criteria, relevant file paths and constraints"),
		"continues":   str(continuesArg),
	}),
}

var takeTaskTool = Tool{
	Name: "take_task",
	Description: "Starts work on a task that already exists (e.g. T-9 on the board, imported from Jira), when the user asks you for it in this conversation. " +
		"The task comes to you in Queued, out of its column, and the user reviews it at the end. Call it, then stop; the task starts right after this run. " +
		"Use start_task only for new work that has no task yet.",
	InputSchema: schema([]string{"task"}, map[string]any{
		"task": str("The task, e.g. T-9"),
	}),
}

var reportTool = Tool{
	Name:        "report_done",
	Description: "Reports to your boss that you finished a task (or that you are blocked). The task moves to Review, to your reviewer if you have one.",
	InputSchema: schema([]string{"summary", "outcome"}, map[string]any{
		"task":    str("The task being reported, e.g. T-3. In a task run it defaults to the current task; otherwise it is required."),
		"summary": str("The summary required by the definition of done, or the problem blocking you"),
		"outcome": str("One line for the user: the result, or what blocks you (max 160 characters)"),
		"verified": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: up to 5 short items (max 120 characters each), only what you really ran or looked at (e.g. \"go test ./... passes\").",
		},
		"not_done": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: up to 5 short items (max 120 characters each): what you skipped, could not run, or did not check by eye or ear. Be honest.",
		},
		"met": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "integer"},
			"description": "The numbers of the task's Done when items that are true now (from the task's Done when list). Leave out when the task has none.",
		},
		"how_it_works": map[string]any{
			"type": "object",
			"description": "Required when this run changed code files (anything but docs / data / images): how the change works, for a developer who did not read the code. " +
				"A lead reporting delegated work may compose it from the subtasks' how_it_works.",
			"properties": map[string]any{
				"flow": str("2-5 plain sentences: how the logic works end to end (max 600 characters)"),
				"parts": map[string]any{
					"type":        "array",
					"description": "1 to 12 main pieces of the code in the flow, in the order they act",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name": str("Class, Class::method, function or component (max 80 characters)"),
							"file": str("Optional: its file, relative to your folder (max 200 characters)"),
							"role": str("What it does in the flow, one line (max 160 characters)"),
						},
						"required": []string{"name", "role"},
					},
				},
			},
			"required": []string{"flow", "parts"},
		},
		"left_for_user": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: up to 10 values only the user can give (e.g. Company registration number), which you left as placeholders. The user answers in the task's comments.",
		},
		"decisions": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question": str("The question for the user (max 300 characters)"),
					"options":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "2 to 5 short choices (max 120 characters each)"},
					"multi":    map[string]any{"type": "boolean", "description": "true if the user may pick several options (default false)"},
				},
				"required": []string{"question", "options"},
			},
			"description": "Optional: up to 5 questions the user answers by picking an option (e.g. whether to open a follow-up task). Use these instead of asking in the summary.",
		},
		"user_steps": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: up to 10 things only a person can do and you could not (a visual check, signing in to an account, a physical device). Never commands, tests or checks you can run yourself, and not a guide to try the work. They appear as a checklist for the user.",
		},
		"files": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: up to 20 files you produced as the deliverable of this task (documents, images, exports), relative to your folder (or absolute, e.g. in the project files folder). They are copied and attached to the task. Do not list code you changed; it is already shown as changes.",
		},
	}),
}

var reviewTools = []Tool{
	{
		Name:        "review_approve",
		Description: "Approves the work of an agent you review. The task goes to the lead who created it, for the final decision.",
		InputSchema: schema([]string{"task"}, map[string]any{
			"task": str("The reviewed task, e.g. T-3"),
			"note": str("Optional: a note for the lead"),
		}),
	},
	{
		Name:        "review_reject",
		Description: "Rejects the work of an agent you review, with concrete feedback. The task goes back to the agent. After 3 rejections or send-backs, the task becomes blocked and goes to the user (or, in full autonomy, to the root lead).",
		InputSchema: schema([]string{"task", "feedback"}, map[string]any{
			"task":     str("The reviewed task, e.g. T-3"),
			"feedback": str("What is wrong and what needs to change, concretely"),
		}),
	},
}

var proposeAgentTool = Tool{
	Name:        "propose_agent",
	Description: "Submits the proposed agent. Call it once, at the end. If you get an error, fix the proposal and call it again.",
	InputSchema: schema([]string{"name", "role", "responsibilities"}, map[string]any{
		"name":             str("One of the names offered in the message, exactly as written"),
		"role":             str("The role, e.g. E-mail & Notifications Developer"),
		"responsibilities": str("Takes: what it is responsible for, and what it does not take"),
		"model":            map[string]any{"type": "string", "enum": []string{"opus", "sonnet", "haiku"}, "description": "The Claude model"},
		"reportsTo":        str("The name of its boss in the team; empty = reports to the user"),
		"reviewedBy":       str("Optional: the name of the agent who reviews its work"),
		"tools": map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string", "enum": []string{"write", "shell", "packages", "git", "web"}},
		},
		"instructions": str("How it works and what it never does"),
		"background":   str("What it knows about this project"),
		"doneDef":      str("What it hands over when it finishes"),
	}),
}

// the project map's tools: only for the cartographer run (Caller.MapRunID)
var mapTools = []Tool{
	{
		Name: "save_diagram",
		Description: "Saves one diagram of the project map; the same key replaces the existing diagram. Limits: key " +
			"lowercase a-z, 0-9 and -, max 40; title 1-80 characters; mermaid 1-20000 characters, starting with flowchart, " +
			"graph, sequenceDiagram, classDiagram, stateDiagram(-v2) or erDiagram; notes max 4000; max 40 nodes; max 12 " +
			"diagrams per project. If you get an error, fix the diagram and call it again.",
		InputSchema: schema([]string{"key", "title", "mermaid"}, map[string]any{
			"key":     str("Short stable id, e.g. overview, checkout-flow, links"),
			"title":   str("The title shown in the list, e.g. Checkout flow"),
			"mermaid": str("The Mermaid source of the diagram"),
			"notes":   str("Markdown under the diagram: what it shows and the main files it is based on"),
			"nodes": map[string]any{
				"type":        "array",
				"description": "The nodes that stand for a file: clicking them opens the file",
				"items": map[string]any{"type": "object", "required": []string{"id", "folder", "path"}, "properties": map[string]any{
					"id":     str("The node's id in the Mermaid source"),
					"folder": map[string]any{"type": "integer", "description": "The folder id from the list in the turn"},
					"path":   str("The file's path, relative to that folder"),
					"line":   map[string]any{"type": "integer", "description": "Optional line number"},
				}},
			},
		}),
	},
	{
		Name:        "delete_diagram",
		Description: "Deletes a diagram of the project map that no longer matches the code (only when redrawing the whole map).",
		InputSchema: schema([]string{"key"}, map[string]any{"key": str("The diagram's key")}),
	},
}

// the HobStack assistant's tools (Caller.AssistantRunID): read, navigation, and the changes (assistant/changes.go:
// each call is one card in its chat, applied or Proposed by the mode). One schema each, whatever the mode.
var assistantTools = []Tool{
	{
		Name:        "get_overview",
		Description: "Returns an overview of HobStack: every project with its status and what needs the user, plus the app version.",
		InputSchema: schema(nil, map[string]any{}),
	},
	{
		Name:        "get_project",
		Description: "Returns one project's details: team, board summary, what needs the user and settings.",
		InputSchema: schema([]string{"project"}, map[string]any{"project": str("The project's name or numeric id")}),
	},
	{
		Name:        "api_get",
		Description: "Reads HobStack's own API (GET only) and returns the JSON, shortened if long. Use it for details the other tools do not give.",
		InputSchema: schema([]string{"path"}, map[string]any{"path": str("The API path, e.g. /api/projects/3/memory")}),
	},
	{
		Name:        "read_help",
		Description: "Returns one help topic about how HobStack works, with the route map of its pages.",
		InputSchema: schema([]string{"topic"}, map[string]any{"topic": str("The topic name, as listed by search_help")}),
	},
	{
		Name:        "search_help",
		Description: "Searches the help topics and returns the matching topic names with a short excerpt.",
		InputSchema: schema([]string{"query"}, map[string]any{"query": str("Words to look for")}),
	},
	{
		Name:        "read_app_log",
		Description: "Returns the last lines of HobStack's own log, with the home folder and secrets hidden.",
		InputSchema: schema(nil, map[string]any{"lines": map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "How many lines, 1 to 200 (default 100)"}}),
	},
	{
		Name:        "open_page",
		Description: "Opens a HobStack page in the user's window; route from read_help / the route map.",
		InputSchema: schema([]string{"route"}, map[string]any{"route": str("The page route, e.g. #/library or #/p/3/memory")}),
	},
	{
		Name:        "draft_bug_report",
		Description: "Opens the Report a bug form prefilled; the user reviews and sends it. Use only for HobStack bugs, not the user's setup.",
		InputSchema: schema([]string{"title", "body", "include_log"}, map[string]any{
			"title":       str("One line: what is wrong"),
			"body":        str("What happened, what was expected and how to reproduce it"),
			"include_log": map[string]any{"type": "boolean", "description": "Attach the recent HobStack log"},
		}),
	},
	{
		Name: "update_project",
		Description: "Changes a project's settings. Give only the fields to change; the user's mode decides whether it happens now " +
			"or waits for their Apply (the answer says which).",
		InputSchema: schema([]string{"project"}, map[string]any{
			"project":       str("The project's name or numeric id"),
			"name":          str("New name"),
			"goal":          str("Goal: what done looks like"),
			"context":       str("Shared context: what every agent of the project reads (stack, conventions, commands)"),
			"category":      str("Category (\"\" = none)"),
			"max_parallel":  map[string]any{"type": "integer", "minimum": 1, "description": "How many agents work at once"},
			"full_autonomy": map[string]any{"type": "boolean", "description": "Full autonomy: agents do not ask, the root decides; turning it on always waits for Apply"},
		}),
	},
	{
		Name:        "add_agent",
		Description: "Adds an agent to a project's team. Without lead it is a root (talks to the user).",
		InputSchema: schema([]string{"project", "name", "role"}, map[string]any{
			"project":          str("The project's name or numeric id"),
			"name":             str("The agent's name, unique in the project"),
			"role":             str("Role, e.g. Go Backend Developer"),
			"model":            str("Model id from get_overview / the agent's model list (e.g. sonnet, opus, haiku); default sonnet"),
			"effort":           str("\"\" (default), low, medium, high, xhigh or max"),
			"lead":             str("The name of the agent it reports to"),
			"reviewer":         str("The name of the agent that reviews its work"),
			"responsibilities": str("What it takes: the area it owns"),
			"instructions":     str("Extra instructions"),
			"background":       str("Who the agent is and what it knows"),
			"done_def":         str("Definition of done"),
		}),
	},
	{
		Name:        "update_agent",
		Description: "Changes an agent of a project. Give only the fields to change.",
		InputSchema: schema([]string{"project", "agent"}, map[string]any{
			"project":          str("The project's name or numeric id"),
			"agent":            str("The agent's current name"),
			"name":             str("New name"),
			"role":             str("Role"),
			"model":            str("Model id (e.g. sonnet, opus, haiku)"),
			"effort":           str("\"\" (default), low, medium, high, xhigh or max"),
			"lead":             str("The name of the agent it reports to, or \"-\" to make it a root (reports to the user)"),
			"reviewer":         str("The name of the agent that reviews its work, or \"-\" for no reviewer"),
			"responsibilities": str("What it takes: the area it owns"),
			"instructions":     str("Extra instructions"),
			"background":       str("Who the agent is and what it knows"),
			"done_def":         str("Definition of done"),
		}),
	},
	{
		Name:        "remove_agent",
		Description: "Detaches an agent from the team (like the canvas): it stops getting work, keeps its tasks and history, and can be linked back.",
		InputSchema: schema([]string{"project", "agent"}, map[string]any{
			"project": str("The project's name or numeric id"),
			"agent":   str("The agent's name"),
		}),
	},
	{
		Name:        "set_library_item",
		Description: "Turns a Library item (skill, MCP server or tool already in the Library) on or off in a project. Turning on always waits for Apply.",
		InputSchema: schema([]string{"project", "item", "on"}, map[string]any{
			"project": str("The project's name or numeric id"),
			"item":    str("The item's name, as in the Library"),
			"on":      map[string]any{"type": "boolean", "description": "true = on in the project, false = off"},
		}),
	},
	{
		Name:        "create_task",
		Description: "Creates a task on a project's board, as the user's New task (it comes back to the user's Review).",
		InputSchema: schema([]string{"project", "title"}, map[string]any{
			"project":     str("The project's name or numeric id"),
			"title":       str("Short title"),
			"description": str("What to do, self-contained"),
			"assignee":    str("The agent's name; empty = the root lead decides"),
			"done_when":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Up to 5 checks that say it is done"},
		}),
	},
	{
		Name:        "start_team",
		Description: "Starts a project's team (agents pick up tasks).",
		InputSchema: schema([]string{"project"}, map[string]any{"project": str("The project's name or numeric id")}),
	},
	{
		Name:        "stop_team",
		Description: "Stops a project's team (no new task starts; running work stops).",
		InputSchema: schema([]string{"project"}, map[string]any{"project": str("The project's name or numeric id")}),
	}, {
		Name: "set_stages",
		Description: "Sets a project's own columns (stages: optional stops between Queued and Review), the WHOLE list in order: " +
			"a stage left out is removed (refused while it has tasks), [] removes them all. Read the current ones with get_project first.",
		InputSchema: schema([]string{"project", "stages"}, map[string]any{
			"project": str("The project's name or numeric id"),
			"stages": map[string]any{"type": "array", "description": "The stages in order", "items": map[string]any{
				"type": "object", "required": []string{"name"},
				"properties": map[string]any{
					"name":   str("Column name, max 40"),
					"kind":   map[string]any{"type": "string", "enum": []string{"work", "check"}, "description": "work (default) or check"},
					"agents": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Agent names, in the order they take tasks"},
				},
			}},
		}),
	},
	{
		Name:        "create_recurring",
		Description: "Creates a recurring task: it puts a task on the board on a schedule (local time).",
		InputSchema: schema([]string{"project", "title", "schedule"}, map[string]any{
			"project":     str("The project's name or numeric id"),
			"title":       str("Short title"),
			"description": str("What to do on each run"),
			"assignee":    str(`The agent's name; "first stage" or empty = the first stage / the root decides`),
			"schedule":    kaiSchedule,
			"auto_accept": map[string]any{"type": "boolean", "description": "Accept each run automatically (default false)"},
		}),
	},
	{
		Name:        "update_recurring",
		Description: "Changes a recurring task. Give only what changes; enabled false pauses it.",
		InputSchema: schema([]string{"project", "recurring"}, map[string]any{
			"project":     str("The project's name or numeric id"),
			"recurring":   str("R-3 or its title"),
			"title":       str("New title"),
			"description": str("New description"),
			"assignee":    str(`The agent's name, or "first stage"`),
			"schedule":    kaiSchedule,
			"auto_accept": map[string]any{"type": "boolean"},
			"enabled":     map[string]any{"type": "boolean"},
		}),
	},
	{
		Name:        "delete_recurring",
		Description: "Deletes a recurring task (the tasks it already made stay).",
		InputSchema: schema([]string{"project", "recurring"}, map[string]any{
			"project":   str("The project's name or numeric id"),
			"recurring": str("R-3 or its title"),
		}),
	},
	{
		Name:        "add_folder",
		Description: "Adds a folder to a project (agents work in one folder and read the others). A missing folder is created. Always waits for Apply.",
		InputSchema: schema([]string{"project", "path"}, map[string]any{
			"project": str("The project's name or numeric id"),
			"path":    str("Absolute path"),
			"name":    str("Short name (default: the folder's name)"),
			"context": str("What this folder holds, for the agents"),
		}),
	},
	{
		Name:        "update_folder",
		Description: "Changes a project folder's name, path (always waits for Apply) or context.",
		InputSchema: schema([]string{"project", "folder"}, map[string]any{
			"project": str("The project's name or numeric id"),
			"folder":  str("The folder's current name or path"),
			"name":    str("New name"),
			"path":    str("New absolute path"),
			"context": str("New context"),
		}),
	},
	{
		Name:        "remove_folder",
		Description: "Removes a folder from a project (files stay on disk; its agents move to the first folder). Always waits for Apply.",
		InputSchema: schema([]string{"project", "folder"}, map[string]any{
			"project": str("The project's name or numeric id"),
			"folder":  str("The folder's name or path"),
		}),
	},
	{
		Name: "install_mcp",
		Description: "Adds a NEW MCP server to the Library and turns it on in a project (a local one is tested first). Always waits " +
			"for Apply. Keys: list only their names in secrets; the user types the values on the card at Apply (never ask for them in " +
			"chat). A remote server's keys are HTTP headers, sent as the user types them (AUTH_TOKEN = Authorization: Bearer <value>). An item already in the Library is turned " +
			"on with set_library_item.",
		InputSchema: schema([]string{"project", "name", "kind"}, map[string]any{
			"project":     str("The project's name or numeric id"),
			"name":        str("Library name, e.g. playwright"),
			"description": str("What it gives the agents (required, max 300 characters)"),
			"kind":        map[string]any{"type": "string", "enum": []string{"local", "remote"}},
			"command":     str("local: the command, e.g. npx"),
			"args":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": `local: the arguments, e.g. ["-y", "@playwright/mcp@latest"]`},
			"url":         str("remote: the server's URL (servers with a sign-in are connected by the user afterwards)"),
			"secrets":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": `The names of the keys it needs, e.g. ["GITHUB_TOKEN"] (local: environment variables; remote: header names, e.g. ["X-Api-Key"], or ["AUTH_TOKEN"] for Authorization: Bearer). No values.`},
		}),
	},
	{
		Name: "install_skill",
		Description: "Adds a skill from a GitHub repository to the Library and turns it on in a project. Always waits for Apply. " +
			"A skill already in the Library is turned on with set_library_item.",
		InputSchema: schema([]string{"project", "repo", "skill"}, map[string]any{
			"project": str("The project's name or numeric id"),
			"repo":    str("owner/repo, e.g. anthropics/skills"),
			"skill":   str("The skill's folder in the repo (its id on skills.sh), e.g. frontend-design"),
			"name":    str("Library name (default: the skill id)"),
		}),
	},
}

// kaiSchedule: the assistant's recurring schedule (its own copy: the agents' scheduleArg may change on its own)
var kaiSchedule = map[string]any{
	"type":        "object",
	"description": "When it runs (local time). every_hours: every N hours; daily: every day at `at`; weekly: on `weekdays` at `at`",
	"properties": map[string]any{
		"kind":        map[string]any{"type": "string", "enum": []string{"every_hours", "daily", "weekly"}},
		"every_hours": map[string]any{"type": "integer", "description": "every_hours: 1-24"},
		"at":          str("daily / weekly: HH:MM, 24h"),
		"weekdays":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": `weekly: days, e.g. ["mon", "wed", "fri"]`},
	},
	"required": []string{"kind"},
}

// The debate tools (Brainstorm as a debate): one per card kind, one fixed schema each. The limits in the
// descriptions are checked by the parser (counts, enums) and by the team (lengths, names).
var brainstormAnswerTool = Tool{
	Name:        "brainstorm_answer",
	Description: "Submits your answer to the brainstorming question. Call it exactly once per run. If you get an error, fix the call and call it again.",
	InputSchema: schema([]string{"stance", "title", "summary", "fragments"}, map[string]any{
		"stance":  str("Your position in a few words, max 40 characters, e.g. \"for it\" or \"only with limits\""),
		"title":   str("Short title of your answer, max 120 characters"),
		"summary": str("One or two sentences, max 240 characters"),
		"fragments": map[string]any{
			"type":        "array",
			"description": "1-8 pieces of your answer the user can select one by one",
			"items": schema([]string{"label", "text"}, map[string]any{
				"label": str("Short name of the piece, max 60 characters"),
				"text":  str("The piece itself, max 600 characters"),
			}),
		},
		"basis": str("What you base it on: files, attachments, what you found in the project; max 500 characters"),
	}),
}

var brainstormReactTool = Tool{
	Name:        "brainstorm_react",
	Description: "Submits your reaction to the others' answers. Call it exactly once per run. If you get an error, fix the call and call it again.",
	InputSchema: schema([]string{"items", "stance"}, map[string]any{
		"items": map[string]any{
			"type":        "array",
			"description": "1-3 reactions, each to another participant",
			"items": schema([]string{"to", "tone", "text"}, map[string]any{
				"to":   str("The name of another participant"),
				"tone": map[string]any{"type": "string", "enum": []string{"agree", "partial", "dispute"}, "description": "agree, partial (you agree in part) or dispute"},
				"text": str("What you say to them, max 600 characters"),
			}),
		},
		"stance": str("Your position after reading them, max 40 characters"),
	}),
}

var brainstormSignoffTool = Tool{
	Name:        "brainstorm_signoff",
	Description: "Submits your sign-off on the verdict. Call it exactly once per run. A note is required with reserve. If you get an error, fix the call and call it again.",
	InputSchema: schema([]string{"status"}, map[string]any{
		"status": map[string]any{"type": "string", "enum": []string{"agree", "reserve"}, "description": "agree, or reserve (you agree with a reservation)"},
		"note":   str("Your note, max 600 characters; required with reserve"),
		"task": map[string]any{
			"type":        "object",
			"description": "Optional: a task you propose",
			"properties":  map[string]any{"title": str("Task title, max 120 characters"), "description": str("What the task is, max 2000 characters")},
			"required":    []string{"title"},
		},
	}),
}

var brainstormVerdictTool = Tool{
	Name:        "brainstorm_verdict",
	Description: "Submits the verdict of the debate. Call it exactly once per run. Owners and sources must be participants (or \"you\" for the user). If you get an error, fix the call and call it again.",
	InputSchema: schema([]string{"headline", "decisions"}, map[string]any{
		"headline": str("The verdict in one line, max 200 characters"),
		"decisions": map[string]any{
			"type":        "array",
			"description": "1-10 decisions",
			"items": schema([]string{"text", "sources"}, map[string]any{
				"text":    str("The decision, max 300 characters"),
				"sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Names of the participants it comes from, or \"you\""},
			}),
		},
		"excluded": map[string]any{
			"type":        "array",
			"description": "Up to 10 things left out",
			"items": schema([]string{"agent", "text", "why"}, map[string]any{
				"agent": str("Whose it was"),
				"text":  str("What was left out, max 300 characters"),
				"why":   str("Why, max 300 characters"),
			}),
		},
		"tasks": map[string]any{
			"type":        "array",
			"description": "Up to 8 tasks that follow",
			"items": schema([]string{"owner", "title"}, map[string]any{
				"owner":       str("The name of the participant who does it"),
				"title":       str("Task title, max 120 characters"),
				"description": str("What to do, max 2000 characters"),
			}),
		},
	}),
}

var brainstormModerateTool = Tool{
	Name:        "brainstorm_moderate",
	Description: "Submits your reading of the round. Call it exactly once. If you get an error, fix the call and call it again.",
	InputSchema: schema([]string{"headline", "points"}, map[string]any{
		"headline": str("Where the team stands, one line, max 160 characters"),
		"points": map[string]any{
			"type":        "array",
			"description": "Up to 15 points",
			"items": schema([]string{"text", "kind", "agents"}, map[string]any{
				"text":   str("The point"),
				"kind":   map[string]any{"type": "string", "enum": []string{"common", "single", "disputed"}, "description": "common (several agree), single (one proposed it) or disputed"},
				"agents": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Names of the participants behind it"},
			}),
		},
		"dispute": map[string]any{
			"type":        "object",
			"description": "Only when something is disputed: the question the user decides, with 2-4 options",
			"properties": map[string]any{
				"question": str("The question"),
				"options": map[string]any{
					"type":        "array",
					"description": "2-4 options",
					"items": schema([]string{"agent", "title"}, map[string]any{
						"agent": str("The participant who holds it"),
						"title": str("Short title"),
						"text":  str("The option"),
					}),
				},
			},
			"required": []string{"question", "options"},
		},
		"prompts": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Up to 3 suggested replies for the user, max 80 characters each"},
	}),
}

// brainstormToolFor is the one tool of a brainstorm card: by kind; the old kinds ("", idea, wild, question) answer.
func brainstormToolFor(kind string) Tool {
	switch kind {
	case "reaction":
		return brainstormReactTool
	case "verdict":
		return brainstormVerdictTool
	case "signoff":
		return brainstormSignoffTool
	}
	return brainstormAnswerTool
}

var proposeSetupTool = Tool{
	Name:        "propose_setup",
	Description: "Submits the project and team proposal. Call it once, at the end. If you get an error, fix the proposal and call it again.",
	InputSchema: schema([]string{"name", "goal", "context", "agents"}, map[string]any{
		"name":      str("The project name, short"),
		"goal":      str("The goal: what done looks like"),
		"context":   str("Shared context for all agents: stack, build/test/run commands, conventions, structure"),
		"rationale": str("Briefly: why this team"),
		"folders": map[string]any{
			"type":        "array",
			"description": "Only with several folders: exactly the given folders, each with a short name and its own context. With one folder you may omit it.",
			"items": schema([]string{"path", "name"}, map[string]any{
				"path":    str("The folder path, exactly as given"),
				"name":    str("Short name, e.g. Client or Landing"),
				"context": str("Context for this folder: stack, build/test/run commands, conventions"),
			}),
		},
		"agents": map[string]any{
			"type":        "array",
			"description": "2-6 agents (at most 12). At least one with an empty reportsTo (reports to the user).",
			"items": schema([]string{"name", "role", "responsibilities", "reportsTo"}, map[string]any{
				"name":             str("Short, unique name, e.g. Rook"),
				"role":             str("The role, e.g. Backend Developer"),
				"model":            map[string]any{"type": "string", "enum": []string{"opus", "sonnet", "haiku"}, "description": "The Claude model"},
				"effort":           effortProp("Optional: how hard it thinks. Leave it out for most agents; high for a lead or reviewer that plans and judges hard work, low for simple, mechanical work"),
				"responsibilities": str("Takes: the kinds of tasks it receives"),
				"reportsTo":        str("The name of the boss in this proposal; empty = reports to the user"),
				"reviewedBy":       str("Optional: the name of the agent who reviews its work"),
				"background":       str("What it knows about this project"),
				"instructions":     str("How it works and what it never does"),
				"doneDef":          str("What it hands over when it finishes"),
				"folder":           str("The agent's folder (a name from folders); empty = the first folder"),
				"tools": map[string]any{
					"type":  "array",
					"items": map[string]any{"type": "string", "enum": []string{"write", "shell", "git"}},
				},
			}),
		},
	}),
}

var tickLeftTool = Tool{
	Name:        "tick_left_for_user",
	Description: "Ticks off items you left for the user (left_for_user) once you have filled them in.",
	InputSchema: schema([]string{"task", "items"}, map[string]any{
		"task":  str("The task, e.g. T-124"),
		"items": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The item numbers, e.g. [1, 3]"},
	}),
}

var installMCPTool = Tool{
	Name: "install_mcp",
	Description: "Asks the user to install an MCP server in this project, so the project's agents get its tools " +
		"(for example a browser, a database or an API). Normally only the user can install it: the request appears in their " +
		"Needs you list with the exact command, and you are told when it is installed or declined. If you are a lead or " +
		"report to the user and the user asked you in chat to install it, it is installed right away (after a quick test), " +
		"unless it needs keys. Its tools are available from your next run. Prefer servers from the official MCP registry " +
		"and their documented command.",
	InputSchema: schema([]string{"name", "description", "reason"}, map[string]any{
		"name":        str("Short name: lowercase letters, digits and dashes, e.g. playwright"),
		"description": str("What the server does, in one line (max 300 characters)"),
		"command":     str("Local server: the program to start, e.g. npx (leave empty for a remote server)"),
		"args":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Local server: its arguments, e.g. [\"-y\", \"@playwright/mcp@latest\"]"},
		"url":         str("Remote server: its http(s) address (leave empty for a local server)"),
		"secrets":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Names of the keys it needs, e.g. [\"GITHUB_TOKEN\"]; the user fills in the values (for a remote server: the HTTP header names, e.g. X-Api-Key, or AUTH_TOKEN for Authorization: Bearer)"},
		"reason":      str("Why you need it, for the user (max 300 characters)"),
	}),
}

var proposeModTool = Tool{
	Name: "propose_mod",
	Description: "Asks the user to install a HobStack mod you built: a folder in your folder with mod.json and main.js " +
		"that adds a feature to the HobStack page. The folder is checked now; the request appears in the user's Needs you " +
		"list, where they see the files and install or decline it (always the user, even with Full autonomy). " +
		"To update a mod you made before, change its folder and propose it again with the same slug.",
	InputSchema: schema([]string{"path"}, map[string]any{
		"path": str("The mod's folder, relative to your folder, e.g. mods/open-prs"),
		"note": str("Optional: what the mod does or what changed, for the user (max 300 characters)"),
	}),
}

var attachFilesTool = Tool{
	Name: "attach_files",
	Description: "Shows the user files you made, so they can open and check them: screenshots, images, SVGs, PDFs, " +
		"exports, generated pages. On a task they go to the task's Files; in a chat they appear in your message. " +
		"Use it whenever you build or check something visual (for example after a screenshot from a test). " +
		"Images, SVGs and PDFs you create on a task are also attached automatically when your run ends.",
	InputSchema: schema([]string{"paths"}, map[string]any{
		"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
			"description": "Up to 20 files, relative to your folder (or absolute inside the project folders), e.g. [\"test-results/checkout.png\"]"},
		"note": str("Optional, chat only: a short line shown with the files, e.g. \"The checkout page on mobile\""),
	}),
}

var deleteFilesTool = Tool{
	Name: "delete_files",
	Description: "Deletes files or folders that you created yourself (for example scratch files, a temporary folder, " +
		"build output you made), without asking the user. Use it instead of rm. It refuses anything you did not create, " +
		"anything outside your folder and anything committed to git; for those, leave them or ask your lead.",
	InputSchema: schema([]string{"paths"}, map[string]any{
		"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
			"description": "Paths relative to your folder (or absolute inside it), e.g. [\".scratch\", \"out/test.log\"]"},
	}),
}

var needCommandTool = Tool{
	Name: "need_command",
	Description: "Tells the user that your task cannot be finished without a command that is blocked in this project " +
		"(see the blocked list in your instructions). The task shows it and waits until the user allows the command on " +
		"this task or in the project, or keeps it blocked. Use it only when there is no reasonable way around the block; " +
		"after calling it, end your run without report_done: you get a note with the user's decision.",
	InputSchema: schema([]string{"command", "why"}, map[string]any{
		"command": str("The exact command you need to run, e.g. \"docker compose up -d db\""),
		"why":     str("One or two sentences: what the task needs it for and why there is no way around it (at most 500 characters)"),
	}),
}

// memoryTools: the project memory, for all the team's agents (and in chat: it is not a file).
var memoryTools = []Tool{
	{
		Name:        "remember",
		Description: "Save or update an entry in the project memory, which every agent of this project sees in each turn. Only for what outlives this task: a general rule behind a send-back, a decision the user made, an architecture or convention choice. Update the existing key instead of adding a near duplicate. Lessons from feedback on your work go under lessons.<your-name>.<topic>. Also for code notes (kind code): how a part of the code works, with the paths it covers, so the next agent does not have to explore it again.",
		InputSchema: schema([]string{"key", "summary"}, map[string]any{
			"key":             str("Short stable key, area.topic (for example ui.dates); 1-60 characters a-z, 0-9, '.', '_', '-'"),
			"summary":         str("One line, at most 140 characters: the rule or fact itself"),
			"text":            str("Optional details (at most 4000 characters): why, examples, exceptions"),
			"task":            str("Optional: the task it came from, e.g. T-124 (default: your current task)"),
			"kind":            map[string]any{"type": "string", "enum": []string{"rule", "code"}, "description": "code = how a part of the code works, with paths"},
			"paths":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Files or folders the note covers, relative to your folder, `<folder name>/path`, or absolute; required for kind code"},
			"expires_in_days": map[string]any{"type": "integer", "description": "Optional: days until this entry expires if nobody reads it (1-90); reading it with recall renews it. Leave empty for rules and decisions; 0 makes it permanent."},
		}),
	},
	{
		Name:        "recall",
		Description: "Read the full text of a project memory entry (who saved it, when, on which task).",
		InputSchema: schema([]string{"key"}, map[string]any{"key": str("The key, as listed in your turn")}),
	},
	{
		Name:        "search_memory",
		Description: "Search the project memory (keys, summaries and texts); use it when your turn says there are more entries.",
		InputSchema: schema([]string{"query"}, map[string]any{"query": str("Words to look for")}),
	},
	{
		Name:        "forget",
		Description: "Delete a project memory entry that is wrong or outdated (it stays in the history with your reason).",
		InputSchema: schema([]string{"key", "reason"}, map[string]any{
			"key":    str("The key"),
			"reason": str("Why it is no longer valid, short"),
		}),
	},
}

var commentTaskTool = Tool{
	Name:        "comment_task",
	Description: "Answers the user in a task's comments (for example after they gave you a value you left for them).",
	InputSchema: schema([]string{"task", "text"}, map[string]any{
		"task": str("The task, e.g. T-124"),
		"text": str("Your reply, short"),
	}),
}

var askUserTool = Tool{
	Name:        "ask_user",
	Description: "Ask the user a question when you need a decision or information only they can give (not for denied commands: those reach the user on their own). After calling it, stop: the answer arrives later as a message. Do not call report_done while you wait.",
	InputSchema: schema([]string{"question"}, map[string]any{
		"question": str("The question, clear and self-contained (what you need and why). Shown as markdown: one or two lines of context, then the question itself; steps as a numbered list, each option you describe as its own line starting with a bold label (**Option A:** ...); no long paragraphs"),
		"options": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: 2-4 short answers the user can pick with one click (the button labels; explain them in the question)",
		},
	}),
}

var addAgentTools = []Tool{
	{
		Name: "add_agent",
		Description: "Adds a new agent to your direct team. Use it only when no current member fits part of the work, or to run " +
			"independent sub-tasks in parallel. Depending on the project, the agent is added at once or the user approves it first; " +
			"the result tells you which. A new agent starts working when you give it a task with create_task.",
		InputSchema: schema([]string{"role", "instructions", "reason"}, map[string]any{
			"name":            str("Optional: leave it out and HobStack gives the agent a playful name from its list (the result says which); set it only if the user asked for a specific name"),
			"role":            str("The role, e.g. QA Engineer"),
			"instructions":    str("How it works and what it never does"),
			"background":      str("Optional: what it knows about this project"),
			"done_definition": str("Optional: what it hands over when it finishes"),
			"model":           map[string]any{"type": "string", "enum": []string{"opus", "sonnet", "haiku"}, "description": "Optional: the Claude model (default sonnet)"},
			"effort":          effortProp("Optional: how hard it thinks (default: Claude Code's default). Leave it out unless the work is clearly very hard (high) or simple and mechanical (low)"),
			"tools": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string", "enum": []string{"write", "shell", "packages", "git", "web"}},
				"description": "Optional: only tools you have yourself (default write)",
			},
			"reason": str("One sentence: why the team needs this agent (the user sees it)"),
		}),
	},
	{
		Name:        "remove_agent",
		Description: "Removes from your team an agent you added, once it has no open tasks. It stays on the canvas, detached, with its history.",
		InputSchema: schema([]string{"name"}, map[string]any{
			"name": str("The agent's name"),
		}),
	},
}

// scheduleArg: a recurring task's schedule (the machine's local time)
var scheduleArg = map[string]any{
	"type":        "object",
	"description": "When it runs (local time). every_hours: every N hours; daily: every day at `at`; weekly: on `weekdays` at `at`",
	"properties": map[string]any{
		"kind":        map[string]any{"type": "string", "enum": []string{"every_hours", "daily", "weekly"}},
		"every_hours": map[string]any{"type": "integer", "description": "every_hours: 1-24"},
		"at":          str("daily / weekly: HH:MM, 24h"),
		"weekdays":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": `weekly: days, e.g. ["mon", "wed", "fri"]`},
	},
	"required": []string{"kind"},
}

var recurringIDArg = str("The recurring task, e.g. R-3 (from list_recurring)")

// recurringTools: leads and roots; changes only at the user's request from chat (checked at call time)
var recurringTools = []Tool{
	{
		Name:        "list_recurring",
		Description: "Lists this project's recurring tasks (R-N): schedule, who does them, on or paused, next run.",
		InputSchema: schema([]string{}, map[string]any{}),
	},
	{
		Name: "create_recurring",
		Description: "Creates a recurring task: it puts a task on the board on a schedule, done by you or an agent of your direct team. " +
			"Use it ONLY when the user asks for it in this chat; otherwise suggest it in your reply. The user decides each run " +
			"(or it is accepted automatically with auto_accept). Check list_recurring first so you do not create a duplicate.",
		InputSchema: schema([]string{"title", "schedule"}, map[string]any{
			"title":       str("Short, clear title"),
			"description": str("What to do on each run and what to report"),
			"assignee":    str(`Who does it: you, an agent of your direct team, or "first stage" (root agent, projects with stages). Default: you`),
			"schedule":    scheduleArg,
			"auto_accept": map[string]any{"type": "boolean", "description": "Accept each run automatically when it finishes (default false)"},
		}),
	},
	{
		Name: "update_recurring",
		Description: "Changes a recurring task when the user asks for it in this chat. Pass only what changes; " +
			"enabled false pauses it, true resumes it.",
		InputSchema: schema([]string{"id"}, map[string]any{
			"id":          recurringIDArg,
			"title":       str("New title"),
			"description": str("New description"),
			"assignee":    str(`Who does it: you, an agent of your direct team, or "first stage"`),
			"schedule":    scheduleArg,
			"auto_accept": map[string]any{"type": "boolean"},
			"enabled":     map[string]any{"type": "boolean", "description": "false = pause, true = resume"},
		}),
	},
	{
		Name:        "delete_recurring",
		Description: "Deletes a recurring task when the user asks for it in this chat. Tasks it already created stay on the board.",
		InputSchema: schema([]string{"id"}, map[string]any{"id": recurringIDArg}),
	},
}

var linkedProjectsTool = Tool{
	Name:        "list_linked_projects",
	Description: "Lists the projects linked with yours: name, goal and root agent. Questions and work requests go to their root agent.",
	InputSchema: schema([]string{}, map[string]any{}),
}

var askProjectTool = Tool{
	Name:        "ask_project",
	Description: "Asks a linked project a question; its root agent answers. The answer arrives later as a message, so continue meanwhile. Only ask what your own team cannot answer.",
	InputSchema: schema([]string{"project", "question"}, map[string]any{
		"project":  str("The linked project's name, exactly as in list_linked_projects"),
		"question": str("The question, clear and self-contained"),
	}),
}

var replyToProjectTool = Tool{
	Name:        "reply_to_project",
	Description: "Answers a question a linked project asked your project (it arrives as a message with a reference like Q-7).",
	InputSchema: schema([]string{"request", "answer"}, map[string]any{
		"request": str("The question's reference, e.g. Q-7"),
		"answer":  str("Your answer, at most 3800 characters"),
	}),
}

var requestWorkTool = Tool{
	Name:        "request_project_work",
	Description: "Asks a linked project to do work for you. It becomes a task for its root agent (usually after the user approves it); its report comes back to you as a message.",
	InputSchema: schema([]string{"project", "title"}, map[string]any{
		"project":     str("The linked project's name, exactly as in list_linked_projects"),
		"title":       str("Short, clear title"),
		"description": str("What is needed, acceptance criteria, how you will use it"),
	}),
}

var proposeLibraryTool = Tool{
	Name: "propose_library_item",
	Description: "Proposes something you built here for the shared Library, so other projects can use it: a script (tool), " +
		"instructions (skill, a folder with SKILL.md) or an MCP server. The user reviews and publishes it; keep using it in this project meanwhile.",
	InputSchema: schema([]string{"kind", "name", "description", "files"}, map[string]any{
		"kind":        map[string]any{"type": "string", "enum": []string{"tool", "skill", "mcp"}},
		"name":        str("lowercase-with-dashes, e.g. pdf-offer"),
		"description": str("One sentence: what it does"),
		"files":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Paths relative to your folder (tool / mcp: max 20 files, 1 MB; skill: max 200 files, 10 MB)"},
		"entry":       str("tool: the file to run, e.g. pdf-offer.sh"),
		"command":     str("mcp (local): the command that starts the server, e.g. python3"),
		"args":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "mcp (local): its arguments; ${DIR} is the server's folder"},
		"url":         str("mcp (remote): the server URL"),
		"needs":       map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"network", "write", "browser", "shell"}}},
		"secrets":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Names of secrets each project provides, e.g. META_TOKEN (not PATH, HOME, LD_*, DYLD_* and similar). For a remote mcp they are HTTP header names, e.g. X-Api-Key, or AUTH_TOKEN (sent as Authorization: Bearer). A tool with secrets cannot use run as its entry."},
	}),
}

var hookIDArg = str("The hook, e.g. H-3 (from list_hooks)")

// hookProps: the fields of a hook rule (create_hook requires name, event, action and text; update_hook takes any)
func hookProps() map[string]any {
	events := append(store.ClaudeHookEvents(), store.BoardHookEvents()...)
	return map[string]any{
		"name":    str("Short name, max 60 characters"),
		"event":   map[string]any{"type": "string", "enum": events, "description": "Claude Code events: PreToolUse, PostToolUse (optional matcher), Stop, SessionStart, UserPromptSubmit, PreCompact (command only). Board events: task_created, report_sent, sent_back, needs_you, run_failed, before_move (from/to), entered_column (column)."},
		"matcher": str("PreToolUse / PostToolUse only: the tool name pattern, e.g. Edit|Write. Empty = every tool"),
		"from":    str("before_move only: the column the task leaves (Queued, In progress, Review, Done, a stage name, or any)"),
		"to":      str("before_move only: the column the task enters (same names, or any)"),
		"column":  str("entered_column only: the column (Queued, In progress, Review, Done or a stage name)"),
		"action":  map[string]any{"type": "string", "enum": []string{store.HookActionCommand, store.HookActionInstruction}, "description": "command runs a shell command; instruction gives text to an agent"},
		"text":    str("The command or the instruction, max 4000 characters"),
		"enabled": map[string]any{"type": "boolean", "description": "Default true"},
	}
}

// hookTools: every agent of the project; changes only at the user's request from chat (checked at call time)
var hookTools = []Tool{
	{
		Name:        "list_hooks",
		Description: "Lists this project's hooks (H-N): event, columns, command or instruction, on or off, who created it.",
		InputSchema: schema([]string{}, map[string]any{}),
	},
	{
		Name: "create_hook",
		Description: "Creates a project hook. Use it ONLY when the user asks for it in this chat; otherwise suggest it in your reply. " +
			"A command runs on the user's machine in the agent's folder (board events: the assignee's folder), with no command rules and no time limit; " +
			"a Claude Code hook can block a tool but never approve one; a before_move command holds the task until it ends. " +
			"An instruction becomes a note to the assignee (board events) or context for the agent (Claude Code events). " +
			"A command hook is sent to the user for approval in Needs you and is not active until they approve; an instruction hook is saved at once. " +
			"Check list_hooks first. Afterwards tell the user exactly what you saved.",
		InputSchema: schema([]string{"name", "event", "action", "text"}, hookProps()),
	},
	{
		Name:        "update_hook",
		Description: "Changes a hook when the user asks for it in this chat. Pass only what changes (an empty string clears matcher / from / to / column; when you change the event, the filters the new event does not use are dropped). A command that would run on a new trigger or with new text goes to the user for approval in Needs you and is not active until they approve. Afterwards tell the user exactly what it does now.",
		InputSchema: schema([]string{"id"}, mergeProps(map[string]any{"id": hookIDArg}, hookProps())),
	},
	{
		Name:        "delete_hook",
		Description: "Deletes a hook when the user asks for it in this chat.",
		InputSchema: schema([]string{"id"}, map[string]any{"id": hookIDArg}),
	},
}

func mergeProps(a, b map[string]any) map[string]any {
	for k, v := range b {
		a[k] = v
	}
	return a
}

// toolsFor returns the union of the tools for the agent's roles.
// Every team agent gets ask_user; the wizard analyst does not.
func toolsFor(c Caller) []Tool {
	if c.AssistantRunID != "" {
		return assistantTools
	}
	if c.MapRunID != "" {
		return mapTools
	}
	if c.NotesRunID != "" {
		return memoryTools // the init run only reads the code and writes code notes
	}
	if c.ModerationID != 0 {
		return []Tool{brainstormModerateTool}
	}
	if c.BrainstormCardID != 0 {
		return []Tool{brainstormToolFor(c.BrainstormKind)}
	}
	if c.DraftID != "" {
		return []Tool{proposeAgentTool}
	}
	if c.SetupID != "" {
		return []Tool{proposeSetupTool} // the wizard analyst has no team tools
	}
	out := []Tool{}
	if c.IsLead {
		out = append(out, leadTools...)
	}
	if c.CanAddAgents {
		// a root without a team gets create_task / list_tasks so it can give work to the new agent in the same run
		if !c.IsLead {
			out = append(out, leadTools[0], leadTools[1])
		}
		out = append(out, addAgentTools...)
		out = append(out, recurringTools...)
	}
	if c.HasParent {
		out = append(out, reportTool)
	}
	if c.IsReviewer {
		out = append(out, reviewTools...)
	}
	// a run on a task in a stage gets the stage's tools, without duplicates
	has := func(name string) bool {
		for _, t := range out {
			if t.Name == name {
				return true
			}
		}
		return false
	}
	if c.StageKind != "" && !has(reportTool.Name) {
		out = append(out, reportTool)
	}
	if c.StageKind == "check" && !has("review_approve") {
		out = append(out, reviewTools...)
	}
	// linked projects: questions for all, answers for roots, work requests for leads
	if c.HasLinks {
		out = append(out, linkedProjectsTool, askProjectTool)
		if c.IsRoot {
			out = append(out, replyToProjectTool)
		}
		if c.CanAddAgents {
			out = append(out, requestWorkTool)
		}
	}
	// a root on a task delivers it with report_done too: the user reviews it (or it is accepted automatically when it
	// is the root's own task and changed no code); also the work requested by a linked project
	if (c.FromRequest || (c.IsRoot && c.TaskID != 0)) && !has(reportTool.Name) {
		out = append(out, reportTool)
	}
	// whoever can report can also leave / tick points for the user and answer in comments
	if has(reportTool.Name) {
		out = append(out, tickLeftTool, commentTaskTool)
	}
	if c.CanWrite {
		out = append(out, proposeLibraryTool)
		// on a task, the agent can delete the files it created itself
		if c.TaskID != 0 {
			out = append(out, deleteFilesTool)
		}
	}
	// on a task: a command blocked in the project that the task cannot do without goes to the user
	if c.TaskID != 0 {
		out = append(out, needCommandTool)
	}
	// run without a task (chat, notifications): changes are made only on a task, started by the agent
	if c.TaskID == 0 {
		out = append(out, startTaskTool, takeTaskTool)
	}
	out = append(out, askUserTool, attachFilesTool, installMCPTool, proposeModTool)
	out = append(out, hookTools...)
	out = append(out, memoryTools...)
	return out
}

func allowed(c Caller, name string) bool {
	for _, t := range toolsFor(c) {
		if t.Name == name {
			return true
		}
	}
	return false
}
