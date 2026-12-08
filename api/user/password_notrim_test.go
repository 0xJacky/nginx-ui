package user

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// cosy trims request strings by default. A password is compared with a stored
// hash, so trimming it would lock out every user whose password starts or ends
// with a space; the login form must keep it as typed.
func TestLoginUserKeepsPasswordEdgeWhitespace(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader(`{"name":" admin ","password":" secret\t"}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var form LoginUser
	if !cosy.BindAndValid(c, &form) {
		t.Fatalf("binding failed: %d %s", recorder.Code, recorder.Body.String())
	}
	if form.Password != " secret\t" {
		t.Fatalf("password = %q, want it unchanged", form.Password)
	}
	if form.Name != "admin" {
		t.Fatalf("name = %q, want the trimmed name", form.Name)
	}
}
