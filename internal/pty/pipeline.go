package pty

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gorilla/websocket"
	"github.com/uozi-tech/cosy/logger"
)

type Pipeline struct {
	Pty       terminal
	ws        *websocket.Conn
	closeOnce sync.Once
}

type terminal interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
}

type Message struct {
	Type MsgType
	Data json.RawMessage
}

const bufferSize = 2048

func NewPipeLine(conn *websocket.Conn) (p Runner, err error) {
	ptmx, err := startTerminal(settings.TerminalSettings.StartCmd)
	if err != nil {
		return nil, fmt.Errorf("start pty error: %w", err)
	}

	p = &Pipeline{
		Pty: ptmx,
		ws:  conn,
	}

	return
}

func (p *Pipeline) ReadWsAndWritePty(errorChan chan error) {
	errorChan <- p.readWsAndWritePty()
}

func (p *Pipeline) readWsAndWritePty() error {
	// This pump is the connection's only reader, so it owns liveness
	// detection. A browser that vanished without a close frame stops
	// answering pings, the read times out and the session is closed, which
	// kills the shell instead of leaving it running until TCP gives up. A live
	// but idle browser keeps answering pings and is never disconnected.
	keepalive := helper.StartWebSocketKeepalive(p.ws)
	defer keepalive.Stop()

	for {
		msgType, payload, err := keepalive.ReadMessage()
		if err != nil {
			if helper.IsUnexpectedWebsocketError(err) {
				return fmt.Errorf("Error ReadWsAndWritePty unexpected close: %w", err)
			}
			return nil
		}
		if msgType != websocket.TextMessage {
			return fmt.Errorf("Error ReadWsAndWritePty Invalid msgType: %v", msgType)
		}

		var msg Message
		err = json.Unmarshal(payload, &msg)
		if err != nil {
			return fmt.Errorf("Error ReadWsAndWritePty json.Unmarshal: %w", err)
		}

		switch msg.Type {
		case TypeData:
			var data string
			err = json.Unmarshal(msg.Data, &data)
			if err != nil {
				return fmt.Errorf("Error ReadWsAndWritePty json.Unmarshal msg.Data: %w", err)
			}

			_, err = p.Pty.Write([]byte(data))

			if err != nil {
				return fmt.Errorf("Error ReadWsAndWritePty write pty: %w", err)
			}
		case TypeResize:
			var win struct {
				Cols uint16
				Rows uint16
			}

			err = json.Unmarshal(msg.Data, &win)
			if err != nil {
				return fmt.Errorf("Error ReadSktAndWritePty Invalid resize message: %w", err)
			}
			err = p.Pty.Resize(win.Cols, win.Rows)
			if err != nil {
				return fmt.Errorf("Error ReadSktAndWritePty set pty size: %w", err)
			}
		case TypePing:
			err = p.ws.WriteControl(websocket.PongMessage, []byte{}, time.Now().Add(time.Second))
			if err != nil {
				return fmt.Errorf("Error ReadSktAndWritePty write pong: %w", err)
			}
		default:
			return fmt.Errorf("Error ReadWsAndWritePty unknown msg.Type %v", msg.Type)
		}
	}
}

func (p *Pipeline) ReadPtyAndWriteWs(errorChan chan error) {
	errorChan <- p.readPtyAndWriteWs()
}

func (p *Pipeline) readPtyAndWriteWs() error {
	buf := make([]byte, bufferSize)
	pending := make([]byte, 0, bufferSize+utf8.UTFMax)
	for {
		n, readErr := p.Pty.Read(buf)
		pending = append(pending, buf[:n]...)
		complete := 0
		for complete < len(pending) && utf8.FullRune(pending[complete:]) {
			_, size := utf8.DecodeRune(pending[complete:])
			complete += size
		}
		// Keep an incomplete trailing rune for the next PTY read. Process
		// complete output even when Read returns both data and an error.
		processedOutput := validString(string(pending[:complete]))
		if len(processedOutput) > 0 {
			// Bound the write so a stalled peer cannot hold the write lock
			// that keepalive pings also need.
			_ = p.ws.SetWriteDeadline(time.Now().Add(helper.WebSocketWriteWait))
			if err := p.ws.WriteMessage(websocket.TextMessage, []byte(processedOutput)); err != nil {
				if helper.IsUnexpectedWebsocketError(err) {
					return fmt.Errorf("Error ReadPtyAndWriteWs websocket write: %w", err)
				}
				return nil
			}
		}
		pending = append(pending[:0], pending[complete:]...)
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("Error ReadPtyAndWriteWs read pty: %w", readErr)
		}
	}
}

func (p *Pipeline) Close() {
	p.closeOnce.Do(func() {
		// Unblock both pumps before releasing the terminal and its child process.
		_ = p.ws.Close()
		if err := p.Pty.Close(); err != nil {
			logger.Error(err)
		}
	})
}

func validString(s string) string {
	if !utf8.ValidString(s) {
		v := make([]rune, 0, len(s))
		for i, r := range s {
			if r == utf8.RuneError {
				_, size := utf8.DecodeRuneInString(s[i:])
				if size == 1 {
					continue
				}
			}
			v = append(v, r)
		}
		s = string(v)
	}
	return s
}
