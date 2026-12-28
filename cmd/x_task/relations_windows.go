package main

import (
	"fmt"
	"strings"
)

// Links between tables are exact. A text filter on "42" would also match
// port 4242, a memory value or an unrelated process with PID 142.
type relation struct {
	owner        ident
	sessionID    uint32
	image, label string
}

func (r relation) matches(row row) bool {
	if r.label == "" {
		return true
	}
	switch v := row.item.(type) {
	case proc:
		if r.owner.PID != 0 {
			return v.ident == r.owner
		}
		if r.image != "" {
			return strings.EqualFold(r.image, v.Name)
		}
		return v.Session == r.sessionID
	case service:
		return v.PID == r.owner.PID && v.ownerBorn == r.owner.Born
	case socket:
		return v.PID == r.owner.PID && v.ownerBorn == r.owner.Born
	case history:
		return strings.EqualFold(r.image, v.Name)
	case session:
		return r.sessionID == v.ID
	}
	return false
}

type priorView struct {
	options   options
	scope     relation
	index     int
	key, find string
	follow    bool
}

func (m *model) related(page int) {
	item := m.selection().item
	if m.shown != nil {
		item = m.inspected
	}
	if m.commandMode {
		item = m.editing
	}
	var scope relation
	switch v := item.(type) {
	case history:
		if page == details || page == processes {
			scope = relation{image: v.Name, label: v.Name}
		}
	case session:
		if page == details || page == processes {
			scope = relation{sessionID: v.ID, label: fmt.Sprintf("session %d", v.ID)}
		}
	default:
		p, ok := processTarget(m.v, item)
		if ok {
			switch page {
			case details, processes, servicesPage, portsPage:
				scope = relation{owner: p.ident, label: fmt.Sprintf("PID %d · %s", p.PID, p.Name)}
			case users:
				scope = relation{sessionID: p.Session, label: fmt.Sprintf("session %d", p.Session)}
			case activity:
				scope = relation{image: p.Name, label: p.Name}
			}
		}
	}
	if scope.label == "" {
		m.notice = "Select a running process, port owner, service, user or app · goto details"
		return
	}
	if m.page == page && scope == m.scope {
		m.shown = nil
		return
	}
	path := append(m.path, priorView{m.options, m.scope, m.index, m.selection().key, m.find, m.follow})
	m.goTo(page)
	m.tree = false
	m.scope = scope
	m.path = path[max(0, len(path)-16):]
	m.rebuild()
}

func (m *model) returnToSource() bool {
	if len(m.path) == 0 {
		return false
	}
	src := m.path[len(m.path)-1]
	m.path = m.path[:len(m.path)-1]
	m.options, m.scope, m.find = src.options, src.scope, src.find
	m.index, m.offset, m.scroll = src.index, 0, 0
	m.follow = false
	m.rebuild()
	m.gotoKey(src.key)
	m.follow = src.follow && m.selection().key == src.key
	return true
}
