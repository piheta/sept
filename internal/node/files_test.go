package node

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
)

func TestFiles(t *testing.T) {
	_, addr := start(t, Config{Token: ""})
	enter := func(id *identity.Identity, room string) (*app, string) {
		a, hello := dial(t, addr)
		a.send(proto.TAuth, proto.Auth{Key: id.Key(), Host: addr, Sig: id.SignRaw(proto.AuthMessage(addr, hello.Nonce))})
		ticket := next[proto.Ready](a, proto.TReady).Files
		a.join(room)
		a.catchUp(room)
		return a, ticket
	}
	alice := newIdentity(t)
	laptop, ticket := enter(alice, "den")
	_, bob := enter(newIdentity(t), "den")
	_, eve := enter(newIdentity(t), "elsewhere")

	piece := []byte("sealed")
	path := "den/" + proto.PieceID(piece)
	big := make([]byte, proto.MaxPiece+1)
	for _, v := range []struct {
		what, method, path, ticket string
		body                       []byte
		status                     int
	}{
		{"no ticket", "PUT", path, "", piece, 403},
		{"another room", "PUT", path, eve, piece, 403},
		{"damaged", "PUT", path, ticket, []byte("sealex"), 400},
		{"too large", "PUT", "den/" + proto.PieceID(big), ticket, big, 400},
		{"not there yet", "GET", path, bob, nil, 404},
		{"put", "PUT", path, ticket, piece, 200},
		{"put again", "PUT", path, bob, piece, 200},
		{"get", "GET", path, bob, nil, 200},
		{"get from another room", "GET", path, eve, nil, 403},
		{"not theirs to delete", "DELETE", path, bob, nil, 200},
		{"still there", "GET", path, bob, nil, 200},
		{"delete", "DELETE", path, ticket, nil, 200},
		{"deleted", "GET", path, bob, nil, 404},
		{"unknown method", "POST", path, ticket, piece, 405},
	} {
		req, err := http.NewRequest(v.method, "http://"+addr+"/files/"+v.path, bytes.NewReader(v.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+v.ticket)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", v.what, err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != v.status || (v.method == "GET" && v.status == 200 && !bytes.Equal(body, piece)) {
			t.Errorf("%s: status %d, %q", v.what, res.StatusCode, body)
		}
	}

	laptop.ws.CloseNow()
	for status := 0; status != http.StatusForbidden; {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://"+addr+"/files/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+ticket)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		status = res.StatusCode
	}
}
