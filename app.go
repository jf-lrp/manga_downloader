package main

import (
	"context"
)

// App holds the state shared between the Go backend and the frontend.
type App struct {
	ctx context.Context
}

func NewApp() *App {
	return &App{}
}

// startup keeps the Wails context so later methods can call runtime functions.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}
