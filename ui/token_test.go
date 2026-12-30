package ui

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"ya-music/utils"
	"ya-music/ya"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestMaskedTokenResize(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DEBUG", "1")
	m := StartUi(nil)
	root, _ := m.Update(m.tokenModel.readTokenFromFile()())
	root, _ = root.Update(keyText("TOKEN_"))
	require.Contains(t, ansi.Strip(root.View().Content), "******")
	paste := strings.Repeat("TOKEN_", 24)
	root, _ = root.Update(tea.PasteMsg{Content: paste})
	root, _ = root.Update(keyCode(tea.KeyLeft))
	for _, size := range []tea.WindowSizeMsg{
		{Width: 120, Height: 34}, {Width: 29, Height: 12}, {Width: 32, Height: 12},
		{Width: 36, Height: 12}, {Width: 45, Height: 16},
		{Width: 64, Height: 20}, {Width: 80, Height: 24}, {Width: 120, Height: 34},
	} {
		root, _ = root.Update(size)
		check := func(model tea.Model, want string) {
			t.Helper()
			view := ansi.Strip(model.View().Content)
			require.NotContains(t, view, "TOKEN_")
			require.Contains(t, view, want)
			require.LessOrEqual(t, lipgloss.Width(view), size.Width)
			require.LessOrEqual(t, lipgloss.Height(view), size.Height)
		}
		field := root.(Model).tokenModel.inputField
		require.True(t, field.Focused())
		require.Equal(t, "TOKEN_"+paste, field.Value())
		require.Equal(t, len(field.Value())-1, field.Position())
		check(root, "> ******")
		checking, _ := root.Update(keyCode(tea.KeyEnter))
		check(checking, "******")
		failed, _ := checking.Update(TokenIncorrectMsg("TOKEN_"))
		check(failed, "Invalid token")
		prompt, _ := checking.Update(TokenCorrectMsg(field.Value()))
		if size.Width < 36 {
			check(prompt, "Y  Plain text in token.txt")
			check(prompt, "N  This session only")
		} else {
			check(prompt, "Y  Save in plain text to token.txt")
			check(prompt, "N  Use for this session only")
		}
	}
	log, err := os.ReadFile(utils.DefaultDebugLogPath)
	require.NoError(t, err)
	require.NotContains(t, string(log), "TOKEN_")
}

type tokenTransport struct{ calls int }

func (tr *tokenTransport) newModel() TokenModel {
	client := utils.NewHttpClient()
	client.SetTransport(tr)
	return NewTokenModel(ya.NewClient(client))
}

func (tr *tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tr.calls++
	body := `{"result":{"account":{"uid":0}}}`
	if req.Header.Get("Authorization") == "OAuth TOKEN_VALID" {
		body = `{"result":{"account":{"uid":1}}}`
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func tokenCheckResult(t *testing.T, check tea.Cmd) tea.Msg {
	t.Helper()
	for _, cmd := range check().(tea.BatchMsg) {
		switch msg := cmd().(type) {
		case TokenCorrectMsg, TokenIncorrectMsg:
			return msg
		}
	}
	t.Fatal("missing validation result")
	return nil
}

func TestTokenValidationAndStorage(t *testing.T) {
	for _, choice := range []string{"Y", "N"} {
		t.Run(choice, func(t *testing.T) {
			t.Chdir(t.TempDir())
			tr := &tokenTransport{}
			m := tr.newModel()
			m, _ = m.Update(m.readTokenFromFile()())
			m, _ = m.Update(tea.PasteMsg{Content: "TOKEN_"})
			m, submit := m.Update(keyCode(tea.KeyEnter))
			m, _ = m.Update(tokenCheckResult(t, submit))
			require.True(t, m.inputField.Focused())
			require.Contains(t, m.render(), "Invalid token")
			m, _ = m.Update(keyText("VALID"))
			require.Empty(t, m.errorMessage)
			m, submit = m.Update(keyCode(tea.KeyEnter))
			m, _ = m.Update(tokenCheckResult(t, submit))
			require.True(t, m.confirmSave)
			m, finish := m.Update(keyText(choice))
			for _, key := range []tea.KeyPressMsg{keyText("y"), keyText("n"), keyCode(tea.KeyEnter)} {
				var extra tea.Cmd
				m, extra = m.Update(key)
				require.Nil(t, extra, "unexpected command for %s after %s", key.String(), choice)
			}
			require.IsType(t, TokenOkMsg{}, finish())
			require.Equal(t, 2, tr.calls)
			if choice == "N" {
				require.NoFileExists(t, utils.TokenFileName)
				return
			}

			m = tr.newModel()
			m, submit = m.Update(m.readTokenFromFile()())
			_, finish = m.Update(tokenCheckResult(t, submit))
			require.IsType(t, TokenOkMsg{}, finish())
			require.Equal(t, 3, tr.calls)
		})
	}
}

func TestInvalidSavedTokenAllowsEmptyInput(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, utils.SaveTokenToFile("TOKEN_INVALID"))
	tr := &tokenTransport{}
	m := tr.newModel()
	m, check := m.Update(m.readTokenFromFile()())
	m, _ = m.Update(tokenCheckResult(t, check))
	require.Contains(t, m.render(), "Token from file is invalid")
	require.NotContains(t, m.render(), "TOKEN_INVALID")
	require.Empty(t, m.inputField.Value())
	m, submit := m.Update(keyCode(tea.KeyEnter))
	m, finish := m.Update(submit())
	require.False(t, m.confirmSave)
	_, extra := m.Update(keyCode(tea.KeyEnter))
	require.Nil(t, extra)
	require.IsType(t, TokenOkMsg{}, finish())
	require.Equal(t, 1, tr.calls)
}
