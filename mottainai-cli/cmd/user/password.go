/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package user

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
	"golang.org/x/term"
)

// readSecret reads a secret from the terminal without echo, or a line of
// stdin when it isn't a terminal.
func readSecret(prompt string, stdin *bufio.Reader) (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func newUserPasswordCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "password",
		Short: "Change the password of your user",
		Long: `Change the password of the signed in user (the user of the API token
or of --apiUser). The current password is required.

Without the flags the passwords are read from the terminal (without echo)
or from stdin: current password, new password and confirmation, one per
line.`,
		Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Fprintln(os.Stderr, err.Error())
				os.Exit(1)
			}
			current, _ := cmd.Flags().GetString("current")
			password, _ := cmd.Flags().GetString("new")

			stdin := bufio.NewReader(os.Stdin)
			if current == "" {
				if current, err = readSecret("Current password: ", stdin); err != nil {
					fail(err)
				}
			}
			if password == "" {
				if password, err = readSecret("New password: ", stdin); err != nil {
					fail(err)
				}
				confirm, err := readSecret("Confirm the new password: ", stdin)
				if err != nil {
					fail(err)
				}
				if confirm != password {
					fail(errors.New("the passwords don't match"))
				}
			}

			if err := client.ChangePassword(fetcher, current, password); err != nil {
				fail(err)
			}
			fmt.Println("Password changed.")
		},
	}
	flags := cmd.Flags()
	flags.String("current", "", "Current password (visible in the shell history: prefer the prompt)")
	flags.String("new", "", "New password (visible in the shell history: prefer the prompt)")
	return cmd
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "Error:", err.Error())
	os.Exit(1)
}
