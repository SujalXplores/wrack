package mask

import "testing"

func TestText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"export OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuv", "export OPENAI_API_KEY=sk-p****"},
		{`export GITHUB_TOKEN="ghp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`, `export GITHUB_TOKEN="ghp_****"`},
		{"//registry.npmjs.org/:_authToken=npm_abcdefghijklmnopqrstuvwxyz1234567890", "//registry.npmjs.org/:_authToken=npm_****"},
		{"export DATABASE_URL=postgres://app:hunter2hunter2@localhost/db", "export DATABASE_URL=postgres://app:****@localhost/db"},
		{"credential.helper = osxkeychain", "credential.helper = osxkeychain"},
		{"export API_KEY=$(op read op://vault/key)", "export API_KEY=$(op read op://vault/key)"},
		{"export PASSWORD=short", "export PASSWORD=****"},
		{"curl -H 'x' sk-ant-api03-abcdefghijklmnopqrstuvwx", "curl -H 'x' sk-a****"},
		{"alias ll='ls -la'", "alias ll='ls -la'"},
		{"export PATH=$HOME/.local/bin:$PATH", "export PATH=$HOME/.local/bin:$PATH"},
	}
	for _, c := range cases {
		if got := Text(c.in); got != c.want {
			t.Errorf("Text(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}
