package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/tinyauthapp/paerser/cli"
	"golang.org/x/crypto/bcrypt"
)

type CreateUserConfig struct {
	Interactive bool   `description:"Create a user interactively."`
	Username    string `description:"Username."`
	Password    string `description:"Password."`
}

func NewCreateUserConfig() *CreateUserConfig {
	return &CreateUserConfig{
		Interactive: false,
		Username:    "",
		Password:    "",
	}
}

func createUserCmd() *cli.Command {
	tCfg := NewCreateUserConfig()

	loaders := []cli.ResourceLoader{
		&cli.FlagLoader{},
	}

	cmd := &cli.Command{
		Name:          "create",
		Description:   "Create a user",
		Configuration: tCfg,
		Resources:     loaders,
	}

	cmd.Run = func(_ []string) error {
		if tCfg.Interactive {
			form := huh.NewForm(
				huh.NewGroup(
					huh.NewInput().Title("Username").Value(&tCfg.Username).Validate(func(s string) error {
						if s == "" {
							return errors.New("username cannot be empty")
						}
						if strings.Contains(s, ":") {
							return errors.New("username cannot contain ':'")
						}
						return nil
					}),
					huh.NewInput().Title("Password").Value(&tCfg.Password).Validate(func(s string) error {
						if s == "" {
							return errors.New("password cannot be empty")
						}
						return nil
					}),
				),
			)

			theme := new(themeBase)

			err := form.WithTheme(theme).Run()
			if err != nil {
				return fmt.Errorf("failed to run interactive prompt: %w", err)
			}
		}

		if tCfg.Username == "" || tCfg.Password == "" {
			cmd.PrintHelp(os.Stdout)
			return errors.New("username and password cannot be empty")
		}

		if strings.Contains(tCfg.Username, ":") {
			return errors.New("username cannot contain ':'")
		}

		passwd, err := bcrypt.GenerateFromPassword([]byte(tCfg.Password), bcrypt.DefaultCost)
		if err != nil {
			return fmt.Errorf("failed to hash password: %w", err)
		}

		passwdStr := string(passwd)

		buf := strings.Builder{}

		fmt.Fprintf(&buf, "Created user '%s'.\n\n", tCfg.Username)
		fmt.Fprint(&buf, "Run the following SQL against the Tinyauth database:\n\n")
		fmt.Fprintln(&buf, renderUserSQL(tCfg.Username, passwdStr, ""))
		fmt.Fprint(&buf, "\n")

		fmt.Println(buf.String())
		return nil
	}

	return cmd
}

func renderUserSQL(username, passwordHash, totpSecret string) string {
	escape := func(value string) string {
		return strings.ReplaceAll(value, "'", "''")
	}
	return fmt.Sprintf(
		"INSERT INTO users (username, password_hash, totp_secret, attributes, disabled)\nVALUES ('%s', '%s', '%s', '{}', false);",
		escape(username), escape(passwordHash), escape(totpSecret),
	)
}
