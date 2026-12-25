package builtin

const automationScheduleInputSchema = `{
	"type":"object",
	"required":["mode"],
	"properties":{
		"mode":{"type":"string","enum":["cron","every","at"]},
		"expr":{"type":"string"},
 "timezone":{"type":"string","description":"IANA time zone for calendar schedules. The daemon zone is the default."},
		"interval":{"type":"string"},
		"time":{"type":"string"},
		"catch_up_policy":{
			"type":"string",
			"enum":["skip_missed","coalesce","replay","run_once_on_catchup"]
		},
		"misfire_grace_seconds":{"type":"integer","minimum":0}
	},
	"additionalProperties":false
}`

const automationJobTriggerInputSchema = `{
 "type":"object",
 "required":["job_id"],
 "properties":{
  "job_id":{"type":"string"},
  "workspace":{"type":"string"},
  "wait":{"type":"boolean"},
  "timeout":{"type":"string"}
 },
 "additionalProperties":false
}`

const failureLimitInputSchema = `{
	"type":"integer",
	"minimum":0,
	"maximum":1000,
	"description":"Pause the job after this many failed scheduled runs in a row. 0 never pauses it. A new job gets 5."
}`
