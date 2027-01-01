package ui

import (
	"errors"
	"fmt"
	"net/http"
	"ya-music/utils"
	"ya-music/ya"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const tokenCheckError = "Network or service error"

type TokenModel struct {
	theme           *theme
	width           int
	client          *ya.Client      // Yandex client for token validation
	inputField      textinput.Model // Text input field for token entry
	loadingSpinner  spinner.Model   // Spinner for loading indication
	errorMessage    string          // Safe validation or save feedback
	uid             int
	currentToken    string // Currently entered or read token
	isCheckingToken bool   // Flag indicating token validation in progress
	confirmSave     bool   // Flag to confirm token saving
	finishing       bool   // Waiting for TokenOkMsg or a save failure
	tokenFromFile   bool   // Flag indicating token was read from file
	displayInput    bool   // Flag to display the input field
}

type (
	TokenCorrectMsg struct {
		token string
		uid   int
	}
	TokenIncorrectMsg    string
	tokenCheckFailedMsg  struct{}
	TokenOkMsg           struct{}
	TokenReadFromFileMsg struct {
		Token string
		Err   error
	}
)

func NewTokenModel(client *ya.Client) TokenModel {
	input := textinput.New()
	input.EchoMode = textinput.EchoPassword
	input.Placeholder = "Paste OAuth token"

	sp := spinner.New()
	sp.Spinner = spinner.Dot

	m := TokenModel{
		client:          client,
		inputField:      input,
		loadingSpinner:  sp,
		displayInput:    false,
		isCheckingToken: true,
	}
	m.setTheme(darkTheme)
	m.Resize(80, 24)
	return m
}

func (m *TokenModel) setTheme(t *theme) {
	m.theme = t
	m.inputField.SetStyles(t.input)
	m.loadingSpinner.Style = t.accent
}

func (m TokenModel) inputFrame() lipgloss.Style {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.theme.accent.GetForeground())
}

func (m *TokenModel) Resize(width, height int) {
	m.width = width - marginLeftStyle.GetHorizontalMargins()
	resizeInput(&m.inputField, m.width-m.inputFrame().GetHorizontalFrameSize())
}

func (m TokenModel) Init() tea.Cmd {
	return tea.Batch(
		m.loadingSpinner.Tick,
		m.readTokenFromFile(),
	)
}

func (m TokenModel) Update(msg tea.Msg) (TokenModel, tea.Cmd) {
	var cmd, fieldCmd tea.Cmd
	if m.inputField.Focused() {
		before := m.inputField.Value()
		m.inputField, fieldCmd = m.inputField.Update(msg)
		if before != m.inputField.Value() {
			m.errorMessage = ""
			m.tokenFromFile = false
		}
	}

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		cmd = m.handleKey(msg)
	case tokenCheckFailedMsg:
		m.isCheckingToken = false
		m.errorMessage = tokenCheckError
		if m.tokenFromFile {
			m.inputField.SetValue(m.currentToken)
		}
		m.displayInput = true
		cmd = m.inputField.Focus()
	case TokenIncorrectMsg:
		m.isCheckingToken = false
		if m.confirmSave {
			m.finishing = false
			m.errorMessage = "Failed to save token"
			break
		}
		m.errorMessage = "Invalid token"
		if m.tokenFromFile {
			m.errorMessage = "Token from file is invalid"
			m.inputField.Reset()
			m.tokenFromFile = false
		}
		m.displayInput = true
		cmd = m.inputField.Focus()
	case TokenCorrectMsg:
		m.errorMessage = ""
		m.isCheckingToken = false
		m.currentToken, m.uid = msg.token, msg.uid
		if m.tokenFromFile || m.currentToken == "" {
			m.finishing = true
			cmd = func() tea.Msg { return TokenOkMsg{} }
		} else {
			m.confirmSave = true
		}
	case TokenReadFromFileMsg:
		cmd = m.handleTokenFile(msg)
	case spinner.TickMsg:
		if m.isCheckingToken {
			m.loadingSpinner, cmd = m.loadingSpinner.Update(msg)
		}
	}

	return m, tea.Batch(cmd, fieldCmd)
}

func (m *TokenModel) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.finishing {
		return nil
	}
	if m.confirmSave {
		switch msg.String() {
		case "y", "Y":
			m.finishing = true
			return m.saveTokenToFile(m.currentToken)
		case "n", "N":
			m.finishing = true
			m.confirmSave = false
			return func() tea.Msg { return TokenOkMsg{} }
		}
		return nil
	}
	if msg.String() != "enter" || m.isCheckingToken {
		return nil
	}

	m.isCheckingToken = true
	m.inputField.Blur()
	token := m.inputField.Value()
	if token == "" {
		return func() tea.Msg { return TokenCorrectMsg{} }
	}
	return tea.Batch(m.loadingSpinner.Tick, m.checkToken(token))
}

func (m *TokenModel) handleTokenFile(msg TokenReadFromFileMsg) tea.Cmd {
	if msg.Err != nil || msg.Token == "" {
		m.isCheckingToken = false
		m.displayInput = true
		return m.inputField.Focus()
	}

	m.tokenFromFile = true
	m.currentToken = msg.Token
	return tea.Batch(m.loadingSpinner.Tick, m.checkToken(msg.Token))
}

func (m TokenModel) render() string {
	header := m.theme.renderScreenHeader("Connect to Yandex Music")

	switch {
	case m.isCheckingToken:
		if m.displayInput && m.inputField.Value() != "" {
			header += "\n\n" + m.inputFrame().Render(m.inputField.View())
		}
		return header + "\n\n" + m.loadingSpinner.View() + " Checking token..."
	case m.confirmSave:
		return header + "\n\n" + m.renderSaveConfirmation()
	case m.displayInput:
		return header + "\n\n" + m.renderInputField()
	default:
		return header
	}
}

func (m TokenModel) checkToken(token string) tea.Cmd {
	return func() tea.Msg {
		m.client.SetToken(token)
		acc, err := m.client.AccountStatus()
		if err == nil && acc.Uid != 0 {
			return TokenCorrectMsg{token: token, uid: acc.Uid}
		}
		m.client.SetToken("")
		status, ok := errors.AsType[*utils.HTTPStatusError](err)
		if err == nil || (ok && (status.StatusCode == http.StatusUnauthorized || status.StatusCode == http.StatusForbidden)) {
			return TokenIncorrectMsg("Invalid token")
		}
		return tokenCheckFailedMsg{}
	}
}

func (m TokenModel) saveTokenToFile(token string) tea.Cmd {
	return func() tea.Msg {
		if err := utils.SaveTokenToFile(token); err != nil {
			return TokenIncorrectMsg("Failed to save token")
		}
		return TokenOkMsg{}
	}
}

func (m TokenModel) readTokenFromFile() tea.Cmd {
	return func() tea.Msg {
		token, err := utils.ReadTokenFromFile()
		return TokenReadFromFileMsg{
			Token: token,
			Err:   err,
		}
	}
}

func (m TokenModel) renderSaveConfirmation() string {
	fileName := m.theme.primary.Bold(true).Render(utils.TokenFileName)
	yesOption := m.theme.accent.Bold(true).Render("Y")
	noOption := m.theme.accent.Bold(true).Render("N")

	status := "Valid token."
	if m.errorMessage != "" {
		status = m.theme.failure.Render(m.errorMessage)
	}
	if m.width < len("Y  Save in plain text to "+utils.TokenFileName) {
		return fmt.Sprintf("%s\n\n%s  Plain text in %s\n%s  This session only", status, yesOption, fileName, noOption)
	}
	return fmt.Sprintf("%s\n\n%s  Save in plain text to %s\n%s  Use for this session only",
		status, yesOption, fileName, noOption)
}

func (m TokenModel) renderInputField() string {
	s := m.inputFrame().Render(m.inputField.View())

	if m.errorMessage != "" {
		s += "\n" + m.theme.failure.Render(m.errorMessage)
	}

	hint := "A blank token may limit downloads."
	if m.width < len(hint) {
		hint = "Blank may limit downloads."
	}
	s += "\n" + m.theme.muted.Render(hint)
	if m.errorMessage == tokenCheckError {
		return s + "\n\n" + m.theme.key.Render("Enter  Retry")
	}
	return s + "\n\n" + m.theme.key.Render("Enter  Continue")
}
