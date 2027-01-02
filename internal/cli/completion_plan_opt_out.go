package cli

var completionCommandOptOut = map[string]struct{}{
	// Browser commands without positional completion.
	"browser act":            {},
	"browser artifact get":   {},
	"browser control":        {},
	"browser download":       {},
	"browser evaluate":       {},
	"browser get":            {},
	"browser login ack":      {},
	"browser login request":  {},
	"browser login resolve":  {},
	"browser login status":   {},
	"browser logs":           {},
	"browser navigate":       {},
	"browser open":           {}, // user-supplied URL
	"provider proxy connect": {}, // user-supplied URL
	"provider proxy recheck": {}, // opaque proxy account ID
	"browser runtime":        {},
	"browser screenshot":     {},
	"browser snapshot":       {},
	"browser upload":         {}, // keep file completion for upload paths
	"browser wait":           {},

	"agent instance move-to-computer cancel":       {},
	"agent instance move-to-computer status":       {},
	"agent instance move-to-computer restore-here": {},
	"session move-to-computer cancel":              {}, // move ID
	"session move-to-computer confirm":             {}, // move ID
	"session move-to-computer dismiss":             {}, // move request ID
	"session move-to-computer status":              {}, // move ID
	// New values / user-authored strings
	"agent create":               {}, // new agent name
	"agent draft":                {}, // natural-language goal
	"app-token create":           {}, // new app token name
	"extension init":             {}, // new extension name
	"notify":                     {}, // notification title
	"profile create":             {}, // new profile name
	"session label create":       {}, // new label name
	"session label-group create": {}, // new group name
	"session folder create":      {}, // new folder name
	"skill create":               {}, // new skill name
	"workspace folder create":    {}, // new folder name
	"worktree create":            {}, // new worktree name

	// File/directory arguments (keep Cobra default file completion)
	"app open":               {}, // file or directory path
	extensionBuildCommand:    {}, // directory path
	"extension dev":          {}, // directory path
	extensionInstallCommand:  {}, // local path or marketplace source
	"extension publish":      {}, // generation directory path
	extensionValidateCommand: {}, // directory path
	"workspace add":          {}, // workspace directory path
	"worktree adopt":         {}, // linked worktree path

	// Commands with built-in ValidArgs
	"browser logins sync": {}, // defines static ValidArgs
	"daemon profile":      {}, // defines static ValidArgs

	// Operation IDs, un-listable run IDs, and other non-entity IDs
	"layout-profile delete":                {}, // window layout profile ID, not an agent profile
	"layout-profile get":                   {}, // window layout profile ID, not an agent profile
	"layout-profile put":                   {}, // window layout profile ID, not an agent profile
	"profile ops retry":                    {}, // profile operation ID
	"account devices rename":               {}, // account device ID
	"account token revoke":                 {}, // account token ID
	"agent instance follow-ups dismiss":    {}, // instance-scoped follow-up ID
	"agent instance follow-ups done":       {}, // instance-scoped follow-up ID
	"agent instance follow-ups reschedule": {}, // instance-scoped follow-up ID
	"agent instance follow-ups snooze":     {}, // instance-scoped follow-up ID
	"agent instance operations resolve":    {}, // instance-scoped operation ID
	"agent instance occurrence":            {}, // occurrence ID (not globally listable)
	"agent skill install-conflict resolve": {}, // install conflict operation ID
	"agent skill review show":              {}, // skill review ID
	"agent skill review approve":           {}, // skill review ID
	"agent skill review reject":            {}, // skill review ID
	"agent skill review revert":            {}, // skill review ID
	"app-token update":                     {}, // app token ID
	"case show":                            {}, // case ID (no completion source)
	"case attempts":                        {}, // case ID (no completion source)
	"case events":                          {}, // case ID (no completion source)
	"case conclude":                        {}, // case ID (no completion source)
	"app-token revoke":                     {}, // app token ID
	"approvals show":                       {}, // tool approval request ID
	"approvals cancel":                     {}, // tool approval request ID
	"approvals resolve":                    {}, // tool approval request ID
	"first-task run":                       {}, // first task ID (no completion source)
	"first-task show":                      {}, // first-task run ID (not listable)
	"first-task cancel":                    {}, // first-task run ID (not listable)
	"first-task routine":                   {}, // first-task run ID (not listable)
	"automation runs get":                  {}, // automation run ID (not listable)
	"automation runs cancel":               {}, // automation run ID (not listable)
	"automation suggestions accept":        {}, // suggestion ID
	"automation suggestions dismiss":       {}, // suggestion ID
	"automation discarded run":             {},
	"automation triggers discarded list":   {},
	"automation triggers get":              {}, // trigger ID
	"automation triggers update":           {}, // trigger ID
	"automation triggers delete":           {}, // trigger ID
	"automation triggers history":          {}, // trigger ID
	"cmd-palette alias set":                {}, // palette command ID
	"cmd-palette alias clear":              {}, // palette command ID
	"cmd-palette bind":                     {}, // palette command ID
	"cmd-palette unbind":                   {}, // palette command ID
	"cmd-palette inspect":                  {}, // palette command ID
	"cmd-palette invoke":                   {}, // palette command ID
	"cmd-palette pin":                      {}, // palette command ID
	"cmd-palette unpin":                    {}, // palette command ID
	"computer add account":                 {}, // account computer ID not yet added locally
	"computer add ssh":                     {}, // SSH host
	"computer setup answer":                {}, // setup operation ID
	"computer setup status":                {}, // setup operation ID
	"computer setup cancel":                {}, // setup operation ID
	"config get":                           {}, // config key path
	"config set":                           {}, // config key path
	"config unset":                         {}, // config key path
	"extension restore":                    {}, // permanently removed built-in name
	"extension search":                     {}, // search query
	"hooks info":                           {}, // hook name
	"loop approve":                         {}, // loop run ID (run-scoped, not listable)
	"loop events":                          {}, // loop run ID (run-scoped, not listable)
	"loop execution result":                {}, // loop execution ID (not globally listable)
	"loop execution show":                  {}, // loop execution ID (not globally listable)
	"loop why":                             {}, // loop run ID (run-scoped, not listable)
	"marketplace categories":               {}, // category query
	"marketplace info":                     {}, // marketplace entry ID
	"marketplace search":                   {}, // search query
	"marketplace sources add":              {}, // source ref
	"marketplace sources refresh":          {}, // source name
	"marketplace sources remove":           {}, // source name
	"mcp allow":                            {}, // MCP server name
	"mcp auth login":                       {}, // MCP server name
	"mcp auth status":                      {}, // MCP server name
	"mcp auth logout":                      {}, // MCP server name
	"mcp check":                            {}, // MCP server name
	"mcp disable":                          {}, // MCP server name
	"mcp enable":                           {}, // MCP server name
	"mcp import":                           {}, // runtime/server ref
	"native-apps allow":                    {}, // local app ID
	"native-apps revoke":                   {}, // agent-scoped app ID
	"native-apps windows":                  {}, // agent-scoped app ID
	"native-apps open":                     {}, // agent-scoped app ID
	"native-apps snapshot":                 {}, // app and window IDs
	"native-apps act":                      {}, // app, window, snapshot and action
	"remote devices approve":               {}, // remote device ID
	"remote devices deny":                  {}, // remote device ID
	"remote devices revoke":                {}, // remote device ID
	"remote devices scopes":                {}, // remote device ID
	"resource delete":                      {}, // resource kind + ID
	"resource get":                         {}, // resource kind + ID
	"resource put":                         {}, // resource kind + ID
	"roles show":                           {}, // role name
	"secret rm":                            {}, // providers/<p>/<slot> or extensions/<e>/<k>, not vault: ref
	"secret set":                           {}, // providers/<p>/<slot> or extensions/<e>/<k>, not vault: ref
	"session subagents show":               {}, // session-scoped subagent ID
	"session subagents cancel":             {}, // session-scoped subagent ID
	"session subagents delete":             {}, // session-scoped subagent ID
	"session subagents archive":            {}, // session-scoped subagent ID
	"session subagents unarchive":          {}, // session-scoped subagent ID
	"session subagents rename":             {}, // session-scoped subagent ID
	"skill disable":                        {}, // skill name
	"skill enable":                         {}, // skill name
	"skill expose":                         {}, // skill name
	"skill info":                           {}, // skill name
	"skill unexpose":                       {}, // skill name
	"skill view":                           {}, // skill name
	"skill where":                          {}, // skill name
	"credential approver confirm":          {}, // approval key ID
	"credential approver remove":           {}, // approval key ID
	"credential cancel":                    {}, // request ID
	"credential deny":                      {}, // request ID
	"credential list":                      {}, // 1Password item reference
	"credential request":                   {}, // executable command and args
	"credential revoke":                    {}, // grant ID
	"credential status":                    {}, // request ID
	"terminal attach":                      {}, // terminal ID
	"terminal exec":                        {}, // executable command and args
	"terminal get":                         {}, // terminal ID
	"terminal kill":                        {}, // terminal ID
	"terminal quote":                       {}, // terminal ID
	"terminal record start":                {}, // terminal ID
	"terminal record stop":                 {}, // terminal ID
	"terminal respond":                     {}, // terminal ID
	"terminal signal":                      {}, // terminal ID
	"tool approve":                         {}, // tool ID
	"tool approvals revoke":                {}, // grant ID
	"tool approvals set":                   {}, // tool ID
	"tool artifact read":                   {}, // artifact URI
	"tool info":                            {}, // tool ID
	"tool invoke":                          {}, // tool ID
	"tool search":                          {}, // search query
	"window activate":                      {}, // window ID
	"window pin":                           {}, // window ID
	"window reorder":                       {}, // window ID
	"window unpin":                         {}, // window ID
	"__internal extension-provider":        {}, // internal hidden command
}
