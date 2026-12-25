package builtin

const automationScheduleInputSchema = `{
	"type":"object",
	"required":["mode"],
	"properties":{
		"mode":{"type":"string","enum":["cron","every","at"]},
		"expr":{
			"type":"string",
			"description":
				"Cron expression with five fields: minute, hour, day of month, month, weekday. Weekdays are 0 to 6 or SUN to SAT."
		},
 "timezone":{"type":"string","description":"IANA time zone for calendar schedules. The daemon zone is the default."},
		"interval":{"type":"string"},
		"time":{
			"type":"string",
			"description":"RFC 3339 instant with an offset, such as 2026-10-08T09:00:00-03:00."
		},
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
