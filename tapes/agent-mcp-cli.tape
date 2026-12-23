# The credentials of the MCP servers the platform gives its agents.
state an external MCP server in the catalog
$ qits agent-mcp credentials list
$ echo "Bearer made-up" | qits agent-mcp credentials set --key env.WEATHER_TOKEN
$ qits agent-mcp credentials delete --key env.WEATHER_TOKEN
state an MCP credential a catalog entry names
$ qits agent-mcp credentials delete --key env.WEATHER_TOKEN
