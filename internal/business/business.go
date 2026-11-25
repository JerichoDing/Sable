// Package business is the UI shell's entry point for renderer-free state,
// decisions and projections. It owns neither storage nor Pi Agent execution.
package business

import "mygo-pilot/internal/business/state"

type AsyncResource[T any] = state.AsyncResource[T]
type AsyncSnapshot[T any] = state.AsyncSnapshot[T]
type AsyncTicket = state.AsyncTicket
type MutationGuard = state.MutationGuard
type DraftForm[T comparable] = state.DraftForm[T]
type RouteHistory[T any] = state.RouteHistory[T]
type HistoryQueue = state.HistoryQueue
type DirectoryIndex = state.DirectoryIndex
type SearchCoordinator[T any] = state.SearchCoordinator[T]

func NewDirectoryIndex(query string) DirectoryIndex { return state.NewDirectoryIndex(query) }
