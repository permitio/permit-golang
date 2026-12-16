package permit_test

import (
	"fmt"
	"strings"
	"time"

	"github.com/permitio/permit-golang/v2"
)

// Build a client with options, and close it when you are done with it. An option overrides the
// environment variable of its setting: leave WithAPIKey out to read the key from PERMIT_API_KEY.
// Printing the client shows a marker in place of the key; this Example prints one field per line.
func ExampleNew() {
	client, err := permit.New(
		permit.WithAPIKey("permit_key_FAKEexample"),
		permit.WithAPIURL("https://permit.example.com/api/"),
		permit.WithPDPURL("http://localhost:7766"),
		permit.WithTimeout(10*time.Second),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer client.Close()

	for field := range strings.SplitSeq(fmt.Sprint(client), ", ") {
		fmt.Println(field)
	}
	// Output:
	// permit.Client{APIKey: "[REDACTED]"
	// APIURL: "https://permit.example.com/api"
	// PDPURL: "http://localhost:7766"
	// APITimeout: 10s
	// PDPTimeout: 10s}
}
