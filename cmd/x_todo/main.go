package main

import (
	"context"
	"fmt"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/Bowen-Xue-ac2/x_work/drafts"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"golang.org/x/term"
	"io"
	"os"
	"time"
)

func main() {
	if err := run(); err != nil {
		if err == desk.ErrReturnHome {
			os.Exit(75)
		}
		fmt.Fprintln(os.Stderr, todo.Clean(err.Error()))
		os.Exit(1)
	}
}
func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "drafts" {
		store, err := drafts.Local()
		if err != nil {
			return err
		}
		return store.Run(os.Stdout, "", "", args[1:])
	}
	if len(args) > 0 && args[0] == "login" {
		var raw []byte
		var e error
		interactive := term.IsTerminal(int(os.Stdin.Fd()))
		if interactive && len(args) == 1 {
			fmt.Fprint(os.Stderr, "Todoist token (hidden) > ")
			raw, e = term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
		} else if !interactive && len(args) == 2 && args[1] == "--stdin" {
			raw, e = io.ReadAll(io.LimitReader(os.Stdin, 2049))
		} else {
			return fmt.Errorf("use x_todo login or pipe the token to login --stdin")
		}
		defer clear(raw)
		if e != nil || len(raw) > 2048 {
			return fmt.Errorf("could not read credential")
		}
		if err := todo.Login(ctx, string(raw), os.Getenv("X_TODO_VERIFY_USER")); err != nil {
			return err
		}
		fmt.Println("Todoist · identity verified · credentials saved")
		return nil
	}
	if len(args) == 1 && args[0] == "status" {
		c, e := todo.Connect()
		if e != nil {
			return e
		}
		items, e := c.Tasks(ctx)
		if e != nil {
			return e
		}
		fmt.Printf("Todoist · live · %d open\n", len(items))
		return nil
	}
	return command(ctx, args)
}
