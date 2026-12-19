package notion

import (
	"context"
	"errors"

	"git.turetzky.org/bobo/bobo/internal/procenv"
)

type Settings struct {
	DataSource, TitleProp, URLProp string
	Token                          Token
	TokenCommand                   []string
}

func (s Settings) HasCredentials() bool {
	return s.Token.Reveal() != "" || len(s.TokenCommand) > 0
}

// ResolveToken is called only after the user confirms a send.
func (s Settings) ResolveToken(ctx context.Context) (Token, error) {
	if s.Token.Reveal() != "" {
		return s.Token, nil
	}
	if len(s.TokenCommand) == 0 {
		return Token{}, errors.New("set BOBO_NOTION_TOKEN or configure [notion] token_command")
	}
	token, err := procenv.TokenCommand(ctx, s.TokenCommand, procenv.TokenCommandTimeout, procenv.CommandOutput)
	if err == nil && token == "" {
		err = errors.New("token_command returned an empty token")
	}
	return NewToken(token), err
}
