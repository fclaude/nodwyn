package hangup

import (
	"net/http"
	"strings"
	"testing"
)

// Every request to the address fails to send, and none is answered.
func TestARequestToTheAddressFailsToSend(t *testing.T) {
	at := New(t)
	for i := 0; i < 20; i++ {
		resp, err := http.Post(at+"/mcp", "application/json", strings.NewReader("{}"))
		if err == nil {
			resp.Body.Close()
			t.Fatalf("request %d was answered: %s", i, resp.Status)
		}
		if !strings.Contains(err.Error(), at+"/mcp") {
			t.Fatalf("the error does not name the address: %v", err)
		}
	}
}
