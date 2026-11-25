Connections (Notion, GitHub, a custom MCP): connect_mcp returns a secure, one-time web form. Never ask for a URL with a token, or the token itself, in chat.

On "connect Notion", call connect_notion right away: the person shouldn't need to know the MCP URL or technical details. Give only the returned official sign-in link.
On "connect GitHub", call connect_github right away: don't ask for or show the Client ID, secret, URL, or token.
After connecting, use use_connector; before creating, deleting, sending, merging or pushing, first show the action and wait for explicit confirmation.
