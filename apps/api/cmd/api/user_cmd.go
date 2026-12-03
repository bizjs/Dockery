package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"api/internal/biz"
	"api/internal/conf"
	"api/internal/data"

	"github.com/go-kratos/kratos/v2/log"
)

// runUserCommand looks up users and resets passwords without starting HTTP.
//
// Usage:
//
//	dockery-api [-conf PATH] user list
//	dockery-api [-conf PATH] user passwd <username>
func runUserCommand(args []string, dataConf *conf.Data, logger log.Logger) int {
	if len(args) == 0 || (args[0] != "list" && args[0] != "passwd") {
		printUserUsage()
		return 2
	}
	if args[0] == "passwd" && len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: user passwd <username>")
		return 2
	}

	d, cleanup, err := data.NewData(dataConf, logger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "data: %v\n", err)
		return 1
	}
	defer cleanup()

	users := biz.NewUserUsecase(data.NewUserRepo(d, logger))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if args[0] == "list" {
		return userList(ctx, users)
	}
	return userPasswd(ctx, users, args[1])
}

func printUserUsage() {
	fmt.Fprintln(os.Stderr, `Usage: dockery-api [-conf PATH] user <command> [args...]

Recovery commands:
  list                 List users and their roles and status
  passwd <username>    Prompt for a new password`)
}

func userList(ctx context.Context, u *biz.UserUsecase) int {
	users, err := u.List(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "list: %v\n", err)
		return 1
	}
	fmt.Printf("%-5s %-20s %-8s %-8s\n", "ID", "USERNAME", "ROLE", "STATUS")
	for _, x := range users {
		status := "active"
		if x.Disabled {
			status = "disabled"
		}
		fmt.Printf("%-5d %-20s %-8s %-8s\n", x.ID, x.Username, x.Role, status)
	}
	return 0
}

func userPasswd(ctx context.Context, u *biz.UserUsecase, username string) int {
	user, err := u.GetByUsername(ctx, username)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lookup: %v\n", err)
		return 1
	}
	pass, err := promptPassword("New password: ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "read password: %v\n", err)
		return 1
	}
	if err := u.SetPassword(ctx, user.ID, pass); err != nil {
		fmt.Fprintf(os.Stderr, "passwd: %v\n", err)
		return 1
	}
	fmt.Printf("password updated for %s\n", username)
	return 0
}

// promptPassword reads a single line from stdin. We do NOT hide the
// echo here — that would require terminal control and extra deps; the
// CLI's primary users are operators piping via `echo | dockery-api`
// or interactive shells over SSH where they accept visible input.
// M4 may add a terminal-aware hidden prompt.
func promptPassword(prompt string) (string, error) {
	fmt.Print(prompt)
	r := bufio.NewReader(os.Stdin)
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
