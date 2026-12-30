/*
Copyright © 2024 JankariTech Pvt. Ltd. info@jankaritech.com

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
GNU General Public License for more details.

You should have received a copy of the GNU General Public License
along with this program. If not, see <http://www.gnu.org/licenses/>.
*/

package tmetric

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/JankariTech/OpenProjectTmetricIntegration/config"
	"github.com/JankariTech/OpenProjectTmetricIntegration/jira"
	"github.com/JankariTech/OpenProjectTmetricIntegration/openproject"
	"github.com/go-resty/resty/v2"
)

type ExternalLink struct {
	Caption string `json:"caption"`
	Link    string `json:"link"`
	IssueId string `json:"issueId"`
}

type Task struct {
	Id           int          `json:"id"`
	Name         string       `json:"name"`
	ExternalLink ExternalLink `json:"externalLink"`
}

type Client struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

type Project struct {
	Id     int    `json:"id"`
	Name   string `json:"name"`
	Client Client `json:"client"`
}

type Tag struct {
	Id         int    `json:"id"`
	Name       string `json:"name"`
	IsWorkType bool   `json:"isWorkType"`
}

type TimeEntry struct {
	Id        int     `json:"id"`
	StartTime string  `json:"startTime"`
	EndTime   string  `json:"endTime"`
	Task      Task    `json:"task"`
	Project   Project `json:"project"`
	Note      string  `json:"note"`
	Tags      []Tag   `json:"tags"`
	User      string
}

type DummyTimeEntry struct {
	IsStarted   bool   `json:"isStarted"`
	ShowIssueId bool   `json:"showIssueId"`
	Duration    int    `json:"duration"`
	IssueId     string `json:"issueId"`
	IssueName   string `json:"issueName"`
	IssueUrl    string `json:"issueUrl"`
	ServiceUrl  string `json:"serviceUrl"`
	ServiceType string `json:"serviceType"`
	Description string `json:"description"`
	TagNames    []string
	ProjectId   int `json:"projectId"`
}

func NewDummyTimeEntry(workPackage openproject.WorkPackage, openProjectUrl string, projectId int) *DummyTimeEntry {
	return &DummyTimeEntry{
		IsStarted:   true,
		ShowIssueId: true,
		Duration:    0,
		IssueId:     fmt.Sprintf("#%v", workPackage.Id),
		IssueName:   workPackage.Subject,
		IssueUrl:    fmt.Sprintf("/work_packages/%v", workPackage.Id),
		ServiceUrl:  openProjectUrl,
		ServiceType: "OpenProject",
		Description: "to-delete-only-created-to-create-an-external-task",
		ProjectId:   projectId,
	}
}

func (timeEntry *TimeEntry) Delete(config config.Config, user User) error {
	httpClient := resty.New()
	_, err := httpClient.R().
		SetAuthToken(config.TmetricToken).
		Delete(
			fmt.Sprintf(
				`%vaccounts/%v/timeentries/%v`,
				config.TmetricAPIV3BaseUrl,
				user.ActiveAccountId,
				timeEntry.Id,
			),
		)
	return err
}

func (timeEntry *TimeEntry) Update(config config.Config, user User) error {
	entryJSON, err := json.Marshal(timeEntry)
	if err != nil {
		return fmt.Errorf("error marshalling tmetric entry to JSON: %v", err)
	}
	httpClient := resty.New()
	resp, err := httpClient.R().
		SetAuthToken(config.TmetricToken).
		SetHeader("Content-Type", "application/json").
		SetBody(entryJSON).
		Put(
			fmt.Sprintf(
				`%vaccounts/%v/timeentries/%v`,
				config.TmetricAPIV3BaseUrl,
				user.ActiveAccountId,
				timeEntry.Id,
			),
		)

	if err != nil || resp.StatusCode() != 200 {
		return fmt.Errorf(
			"could not update time entry. Error: '%v'. HTTP status code: %v", err, resp.StatusCode(),
		)
	}
	return nil
}

func (timeEntry *TimeEntry) GetPossibleWorkTypes(config config.Config, user User) ([]Tag, error) {
	httpClient := resty.New()

	resp, err := httpClient.R().
		SetAuthToken(config.TmetricToken).
		SetHeader("Content-Type", "application/json").
		SetQueryParam("projectId", strconv.Itoa(timeEntry.Project.Id)).
		Get(fmt.Sprintf(
			`%vaccounts/%v/timeentries/tags`,
			config.TmetricAPIV3BaseUrl,
			user.ActiveAccountId,
		))
	if err != nil || resp.StatusCode() != 200 {
		return nil, fmt.Errorf(
			"could not get tags from t-metric\n"+
				"Error : '%v'. HTTP-Status-Code: %v",
			err, resp.StatusCode(),
		)
	}
	var tags []Tag
	err = json.Unmarshal(resp.Body(), &tags)
	if err != nil {
		return nil, fmt.Errorf("error parsing response: %v", err)
	}
	var workTypes []Tag
	for _, tag := range tags {
		if tag.IsWorkType {
			workTypes = append(workTypes, tag)
		}
	}
	return workTypes, nil
}

// GetIssueIdAsInt returns the issue id as an integer
// the issue Id in tmetric is a string e.g. #1234, but for OpenProject we need the integer to construct the URLs
func (timeEntry *TimeEntry) GetIssueIdAsInt() (int, error) {
	issueRegex, err := regexp.Compile(`#(\d+)`)
	if err != nil {
		return 0, err
	}
	issueIdStr := issueRegex.FindStringSubmatch(timeEntry.Task.ExternalLink.IssueId)
	if len(issueIdStr) != 2 {
		return 0, fmt.Errorf(
			"could not find valid OpenProject workpackage id in tmetric task '%v'",
			timeEntry.Task.ExternalLink.IssueId,
		)
	}
	return strconv.Atoi(issueIdStr[1])
}

/*
this is the only way to create an external task in tmetric.
This task is needed to have an issueId of OpenProject assigned to a time entry.
*/
func CreateDummyTimeEntry(
	dummyTimeEntry DummyTimeEntry, tmetricUser User, config *config.Config,
) (*TimeEntry, error) {
	dummyTimerString, _ := json.Marshal(dummyTimeEntry)
	httpClient := resty.New()
	resp, err := httpClient.R().
		SetAuthToken(config.TmetricToken).
		SetHeader("Content-Type", "application/json").
		SetBody(dummyTimerString).
		Post(fmt.Sprintf(
			`%vaccounts/%v/timer/issue`,
			config.TmetricAPIBaseUrl,
			tmetricUser.ActiveAccountId,
		))
	if err != nil || resp.StatusCode() != 200 {
		return nil, fmt.Errorf(
			"could not create dummy time entry. Is 'tmetric.dummyProjectId' set correctly in the config?\n"+
				"Error : '%v'. HTTP-Status-Code: %v",
			err, resp.StatusCode(),
		)
	}

	resp, err = httpClient.R().
		SetAuthToken(config.TmetricToken).
		SetQueryString("userId=" + strconv.Itoa(tmetricUser.Id)).
		Get(
			fmt.Sprintf(
				`%vaccounts/%v/timeentries/latest`,
				config.TmetricAPIV3BaseUrl,
				tmetricUser.ActiveAccountId,
			),
		)

	if err != nil || resp.StatusCode() != 200 {
		return nil, fmt.Errorf(
			"could not find latest time entry. Error : '%v'. HTTP-Status-Code: %v",
			err, resp.StatusCode(),
		)
	}
	latestTimeEntry := TimeEntry{}
	err = json.Unmarshal(resp.Body(), &latestTimeEntry)

	if err != nil || latestTimeEntry.Note != "to-delete-only-created-to-create-an-external-task" {
		return nil, fmt.Errorf(
			"could not find dummy time entry",
		)
	}
	return &latestTimeEntry, nil
}

func (timeEntry *TimeEntry) GetWorkType() (string, error) {
	for _, tag := range timeEntry.Tags {
		if tag.IsWorkType {
			return tag.Name, nil
		}
	}
	return "", fmt.Errorf("no work type found")
}

func (timeEntry *TimeEntry) ConvertToOpenProjectTimeEntry(activity openproject.Activity) (openproject.TimeEntry, error) {
	opTimeEntry := openproject.TimeEntry{
		Ongoing: false,
	}
	opTimeEntry.Comment.Raw = timeEntry.Note
	issueId, err := timeEntry.GetIssueIdAsInt()
	if err != nil {
		return openproject.TimeEntry{}, err
	}
	opTimeEntry.Links.WorkPackage.Href = fmt.Sprintf("/api/v3/work_packages/%d", issueId)
	opTimeEntry.Links.Activity.Href = fmt.Sprintf("/api/v3/time_entries/activities/%d", activity.Id)
	iso8601Duration, spentOn, err := timeEntry.GetIso8601Duration()
	if err != nil {
		return openproject.TimeEntry{}, err
	}
	opTimeEntry.Hours = iso8601Duration
	opTimeEntry.SpentOn = spentOn
	return opTimeEntry, err
}

func (timeEntry *TimeEntry) ConvertToJiraWorklog(config config.Config, tmetricUser User) (jira.Worklog, error) {
	duration, err := timeEntry.GetDuration()
	if err != nil {
		return jira.Worklog{}, err
	}
	started, err := timeEntry.getParsedTime(true, tmetricUser.TimeZone.Id)
	if err != nil {
		return jira.Worklog{}, err
	}
	var commentContent []jira.CommentNode
	commentText := timeEntry.Note
	if config.JiraAppendTmetricUserToComment {
		commentText += " - " + tmetricUser.Name
	}
	if commentText != "" {
		commentContent = append(commentContent, jira.CommentNode{Type: "text", Text: commentText})
	}
	return jira.Worklog{
		Key: timeEntry.Task.ExternalLink.IssueId,
		Comment: jira.Comment{
			Type:    "doc",
			Version: 1,
			Content: []jira.CommentNode{
				{Type: "paragraph", Content: commentContent},
			},
		},
		Started:          started.Format("2006-01-02T15:04:05.000-0700"),
		TimeSpentSeconds: int(duration.Seconds()),
		Tmetric: jira.Tmetric{
			UserDisplayName: tmetricUser.Name,
			UserId:          tmetricUser.Id,
		},
	}, nil
}

func (timeEntry *TimeEntry) getParsedTime(startTime bool, timezone string) (time.Time, error) {
	stringToParse := ""
	if startTime {
		stringToParse = timeEntry.StartTime
	} else {
		stringToParse = timeEntry.EndTime
	}

	if timezone == "" {
		timezone = "UTC"
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to load time zone: %v", err)
	}

	timeParsed, err := time.ParseInLocation("2006-01-02T15:04:05", stringToParse, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to parse time: %v", err)
	}
	return timeParsed, nil
}

func (timeEntry *TimeEntry) GetDuration() (time.Duration, error) {
	startTimeParsed, err := timeEntry.getParsedTime(true, "")
	if err != nil {
		return 0, err
	}
	endTimeParsed, err := timeEntry.getParsedTime(false, "")
	if err != nil {
		return 0, err
	}

	duration := endTimeParsed.Sub(startTimeParsed)
	if duration < 0 {
		return 0, fmt.Errorf("end time is before start time")
	}

	return duration, nil
}

func (timeEntry *TimeEntry) GetIso8601Duration() (string, string, error) {
	duration, err := timeEntry.GetDuration()
	if err != nil {
		return "", "", err
	}
	iso8601Duration := fmt.Sprintf(
		"P%dDT%dH%dM%dS",
		int(duration.Hours()/24),
		int(duration.Hours())%24,
		int(duration.Minutes())%60,
		int(duration.Seconds())%60,
	)
	startTimeParsed, err := timeEntry.getParsedTime(true, "")
	if err != nil {
		return "", "", err
	}
	spentOn := startTimeParsed.Format("2006-01-02")
	return iso8601Duration, spentOn, nil
}

func (timeEntry *TimeEntry) GetHumanReadableDuration() (string, error) {
	duration, err := timeEntry.GetDuration()
	if err != nil {
		return "", err
	}

	readableDuration := fmt.Sprintf("%02d:%02d", int(duration.Hours()), int(duration.Minutes())%60)

	return readableDuration, nil
}

func (timeEntry *TimeEntry) TagAsTransferredToOpenProject(config config.Config) {
	timeEntry.Tags = append(timeEntry.Tags, Tag{Name: config.TmetricTagTransferredToOpenProject})
}
