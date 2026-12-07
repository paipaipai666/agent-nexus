package tools

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type TodoItem struct {
	ID          int
	Description string
	Status      string
	CreatedAt   string
	UpdatedAt   string
}

type TodoList struct {
	DB        *sql.DB
	SessionID string
	Items     []TodoItem
	NextID    int
}

var validTodoStatuses = map[string]struct{}{"pending": {}, "in_progress": {}, "done": {}}

func NewTodoList(db *sql.DB, sessionID string) (*TodoList, error) {
	list := &TodoList{DB: db, SessionID: sessionID, NextID: 1}
	if db == nil || sessionID == "" {
		return list, nil
	}
	rows, err := db.Query(`SELECT id, description, status, created_at, updated_at
		FROM session_todos WHERE session_id = ? ORDER BY id`, sessionID)
	if err != nil {
		return list, nil
	}
	defer rows.Close()
	for rows.Next() {
		var item TodoItem
		if err := rows.Scan(&item.ID, &item.Description, &item.Status, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		list.Items = append(list.Items, item)
		if item.ID >= list.NextID {
			list.NextID = item.ID + 1
		}
	}
	return list, rows.Err()
}

func todoTimestamp() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.999999+00:00")
}

func (l *TodoList) Add(description string) TodoItem {
	now := todoTimestamp()
	item := TodoItem{ID: l.NextID, Description: description, Status: "pending", CreatedAt: now, UpdatedAt: now}
	l.Items = append(l.Items, item)
	l.NextID++
	l.persist(item)
	return item
}

func (l *TodoList) Update(itemID int, status string) (TodoItem, error) {
	if _, ok := validTodoStatuses[status]; !ok {
		return TodoItem{}, fmt.Errorf("Invalid status: %q. Must be one of ('pending', 'in_progress', 'done')", status)
	}
	for index := range l.Items {
		if l.Items[index].ID == itemID {
			l.Items[index].Status = status
			l.Items[index].UpdatedAt = todoTimestamp()
			l.persist(l.Items[index])
			return l.Items[index], nil
		}
	}
	return TodoItem{}, fmt.Errorf("Todo item %d not found", itemID)
}

func (l *TodoList) persist(item TodoItem) {
	if l.DB == nil || l.SessionID == "" {
		return
	}
	_, _ = l.DB.Exec(`INSERT OR REPLACE INTO session_todos
		(id, session_id, description, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		item.ID, l.SessionID, item.Description, item.Status, item.CreatedAt, item.UpdatedAt)
}

func (l *TodoList) FormatContext() string {
	active := false
	for _, item := range l.Items {
		if item.Status != "done" {
			active = true
			break
		}
	}
	if !active {
		return ""
	}
	lines := []string{"== 当前任务清单 =="}
	for _, item := range l.Items {
		marker := map[string]string{"done": "[✓]", "in_progress": "[→]", "pending": "[·]"}[item.Status]
		if marker == "" {
			marker = "[·]"
		}
		lines = append(lines, fmt.Sprintf("- %s %s", marker, item.Description))
	}
	return strings.Join(lines, "\n") + "\n\n"
}

func (l *TodoList) Format() string {
	items := l.Items
	if len(items) == 0 {
		return "No todo items."
	}
	lines := []string{}
	for _, item := range items {
		marker := map[string]string{"done": "[✓]", "in_progress": "[→]", "pending": "[·]"}[item.Status]
		if marker == "" {
			marker = "[·]"
		}
		lines = append(lines, fmt.Sprintf("#%d %s %s", item.ID, marker, item.Description))
	}
	return strings.Join(lines, "\n")
}

func (l *TodoList) AllDone() bool {
	if len(l.Items) == 0 {
		return false
	}
	for _, item := range l.Items {
		if item.Status != "done" {
			return false
		}
	}
	return true
}
