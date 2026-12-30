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

package cmd

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/JankariTech/OpenProjectTmetricIntegration/jira"
	"github.com/JankariTech/OpenProjectTmetricIntegration/openproject"
	"github.com/JankariTech/OpenProjectTmetricIntegration/tmetric"
	"github.com/manifoldco/promptui"
	"github.com/spf13/cobra"
)

var batchMode bool

type ProjectManagement int

type tmetricEntryBatch struct {
	entries     []tmetric.TimeEntry
	projectName string
	clientId    int
}

const (
	OpenProject ProjectManagement = iota
	Jira
)

func validateOpenProjectWorkPackage(input string) error {
	if len(input) > 0 {
		matched, err := regexp.MatchString(`^[a-zA-Z0-9-]+$`, input)
		if err != nil || !matched {
			return errors.New("Invalid WP")
		}
	}
	return nil
}

func handleEntriesWithoutIssue(timeEntries []tmetric.TimeEntry) error {
	entriesWithoutLink := tmetric.GetEntriesWithoutLinkToProjectManagement(cfg, timeEntries, nil)
	if len(entriesWithoutLink) > 0 {
		fmt.Println("Some time-entries do not have any workpackage / issue assigned")
	}

	var batches []*tmetricEntryBatch

	var singularPluralOutput string
	batchIndex := make(map[int]int) // project ID → index (batch mode only)
	if batchMode {
		// create batches by project
		for _, entry := range entriesWithoutLink {
			idx, ok := batchIndex[entry.Project.Id]
			if !ok {
				idx = len(batches)
				batchIndex[entry.Project.Id] = idx
				batches = append(batches, &tmetricEntryBatch{
					clientId:    entry.Project.Client.Id,
					projectName: entry.Project.Name,
				})
			}
			batches[idx].entries = append(batches[idx].entries, entry)
		}
		singularPluralOutput = "these entries"
	} else {
		// every batch has just a single entry
		for _, entry := range entriesWithoutLink {
			batches = append(batches, &tmetricEntryBatch{
				entries:     []tmetric.TimeEntry{entry},
				clientId:    entry.Project.Client.Id,
				projectName: entry.Project.Name,
			})
		}
		singularPluralOutput = "this entry"
	}

	for _, batch := range batches {
		fmt.Printf("Project: '%v'\n", batch.projectName)
		for _, entry := range batch.entries {
			fmt.Printf("  - %v: %v %v-%v\n", entry.User, entry.Note, entry.StartTime, entry.EndTime)
		}

		foundInProjectManagement := false
		for !foundInProjectManagement {
			getWPPrompt := promptui.Prompt{
				Label:    fmt.Sprintf("WP number/issue ID to be assigned to %s (↵ to skip)", singularPluralOutput),
				Validate: validateOpenProjectWorkPackage,
			}
			workPackageId, err := getWPPrompt.Run()
			if err != nil {
				return fmt.Errorf("prompt failed: %v", err)
			}

			if workPackageId == "" {
				fmt.Println("skipping")
				foundInProjectManagement = true
				continue
			}

			var pmType ProjectManagement
			if slices.Contains(cfg.JiraTmetricClientIds, batch.clientId) {
				pmType = Jira
			} else if slices.Contains(cfg.OpenProjectTmetricClientIds, batch.clientId) {
				pmType = OpenProject
			} else {
				fmt.Println("invalid Project Client ID, skipping")
				foundInProjectManagement = true
				continue
			}

			dummyTimeEntry := tmetric.DummyTimeEntry{
				IsStarted:   true,
				ShowIssueId: true,
				Duration:    0,

				Description: "to-delete-only-created-to-create-an-external-task",
				ProjectId:   cfg.TmetricDummyProjectId,
			}

			if pmType == OpenProject {
				workPackage, err := openproject.GetWorkpackage(workPackageId, cfg)
				if err != nil {
					fmt.Printf("%v\n", err)
					foundInProjectManagement = false
					continue
				}

				// only OpenProject has a plausibility checks for now
				if !implausibleProjectConfirmation(
					workPackage,
					workPackage.Embedded.Project.Active,
					"This project is NOT active! ",
					"Do you want to use a WP from an INACTIVE project?",
				) {
					foundInProjectManagement = false
					continue
				}

				if !implausibleProjectConfirmation(
					workPackage,
					workPackage.Embedded.Project.Favorited,
					"This project is none of your favorite projects!",
					"Do you really want to use a WP from a not-favorite project?",
				) {
					foundInProjectManagement = false
					continue
				}

				if !implausibleProjectConfirmation(
					workPackage,
					workPackage.Embedded.Assignee.Name == tmetricUser.Name || workPackage.Embedded.Assignee.Name == cfg.OpenProjectTeam,
					fmt.Sprintf("This WP is not assigned to you but to '%s'!", workPackage.Embedded.Assignee.Name),
					"Do you really want to use a WP that is not assigned to you?",
				) {
					foundInProjectManagement = false
					continue
				}

				dummyTimeEntry.IssueId = fmt.Sprintf("#%v", workPackage.Id)
				dummyTimeEntry.IssueName = workPackage.Subject
				dummyTimeEntry.IssueUrl = fmt.Sprintf("/work_packages/%v", workPackage.Id)
				dummyTimeEntry.ServiceUrl = cfg.OpenProjectUrl
				dummyTimeEntry.ServiceType = "OpenProject"
			} else {
				issue, err := jira.GetIssue(workPackageId, cfg)

				if err != nil {
					fmt.Printf("%v\n", err)
					foundInProjectManagement = false
					continue
				}

				dummyTimeEntry.IssueId = issue.Key
				dummyTimeEntry.IssueName = issue.Fields.Summary
				dummyTimeEntry.IssueUrl = fmt.Sprintf("/browse/%v", issue.Key)
				dummyTimeEntry.ServiceUrl = cfg.JiraUrl
			}

			err = updateLinkForBatch(dummyTimeEntry, batch)
			if err != nil {
				fmt.Printf("%v\n", err)
			}
			foundInProjectManagement = true
		}

	}
	return nil
}

func updateLinkForBatch(dummyTimeEntry tmetric.DummyTimeEntry, batch *tmetricEntryBatch) error {
	spinner := newSpinner()
	defer spinner.Stop()

	prompt := promptui.Prompt{
		Label: fmt.Sprintf(
			"WP/Issue: %v. Subject: %v. Update t-metric entries",
			dummyTimeEntry.IssueId, dummyTimeEntry.IssueName,
		),
		IsConfirm: true,
	}
	updateTmetricConfirmation, err := prompt.Run()
	if err != nil {
		return err
	}

	if strings.ToLower(updateTmetricConfirmation) == "y" {
		spinner.Start()
		latestTimeEntry, err := tmetric.CreateDummyTimeEntry(dummyTimeEntry, tmetricActor, cfg)
		if err != nil {
			return err
		}

		_ = latestTimeEntry.Delete(*cfg, tmetricActor)

		for _, entry := range batch.entries {
			spinner.Stop()
			spinner.Prefix = fmt.Sprintf("Updating t-metric entry '%v'", entry.Note)
			spinner.Start()
			entry.Task = latestTimeEntry.Task
			err = entry.Update(*cfg, tmetricActor)
			if err != nil {
				spinner.FinalMSG = "❌\n"
				return err
			}

		}
		spinner.FinalMSG = "✔️\n"
		spinner.Stop()
	}
	return nil
}

func implausibleProjectConfirmation(
	workPackage openproject.WorkPackage, condition bool, issue string, question string,
) bool {
	if condition {
		return true
	}
	prompt := promptui.Prompt{
		Label: fmt.Sprintf(
			"⚠️  Found WP '%s' in the project '%s'. %s %s",
			workPackage.Subject, workPackage.Embedded.Project.Name, issue, question,
		),
		IsConfirm: true,
	}
	result, err := prompt.Run()
	return err == nil && result == "y"
}

func handleEntriesWithoutWorkType(timeEntries []tmetric.TimeEntry) error {
	entriesWithoutWorkType := tmetric.GetEntriesWithoutWorkType(timeEntries, nil)
	for _, entry := range entriesWithoutWorkType {
		// work-types are only relevant for OpenProject WP
		if slices.Contains(cfg.OpenProjectTmetricClientIds, entry.Project.Client.Id) {
			fmt.Println("Some time-entries do not have any work type assigned")
			break
		}

	}

	sp := newSpinner()
	defer sp.Stop()
	for _, entry := range entriesWithoutWorkType {
		// work-types are only relevant for OpenProject WP
		if slices.Contains(cfg.OpenProjectTmetricClientIds, entry.Project.Client.Id) {
			possibleWorkTypes, err := entry.GetPossibleWorkTypes(*cfg, tmetricUser)

			if err != nil {
				return err
			}

			if len(possibleWorkTypes) == 0 {
				return fmt.Errorf("could not find any work types for project %v", entry.Project.Name)
			}

			var promptItems []string
			for _, workType := range possibleWorkTypes {
				promptItems = append(promptItems, workType.Name)
			}
			promptItems = append(promptItems, "skip")
			promptSelectWorkType := promptui.Select{
				Label: fmt.Sprintf(
					"%v => %v %v-%v. Select work-type",
					entry.Project.Name, entry.Note, entry.StartTime, entry.EndTime,
				),
				Items: promptItems,
			}
			_, workType, err := promptSelectWorkType.Run()
			if err != nil {
				return fmt.Errorf("prompt failed: %v", err)
			}
			if workType == "skip" {
				fmt.Println("skipping")
				continue
			}

			promptConfirm := promptui.Prompt{
				Label: fmt.Sprintf(
					"Work-type: %v. Update t-metric entry", workType,
				),
				IsConfirm: true,
			}
			updateTmetricConfirmation, err := promptConfirm.Run()
			if strings.ToLower(updateTmetricConfirmation) == "y" {
				entry.Tags = append(entry.Tags, tmetric.Tag{Name: workType, IsWorkType: true})
				sp.Start()
				sp.Prefix = fmt.Sprintf("Updating t-metric entry '%v' ", entry.Note)
				sp.FinalMSG = "❌\n"

				err = entry.Update(*cfg, tmetricUser)
				if err != nil {
					return err
				}
				sp.FinalMSG = "✔️\n"
				sp.Stop()
			}
		}

	}
	return nil
}

var tmetricCmd = &cobra.Command{
	Use:   "tmetric",
	Short: "check the validity of the tmetric data",
	Long:  ``,
	PreRunE: func(cmd *cobra.Command, args []string) error {
		_, err := time.Parse("2006-01-02", startDate)
		if err != nil {
			return fmt.Errorf("start date is not in the format YYYY-MM-DD")
		}
		_, err = time.Parse("2006-01-02", endDate)
		if err != nil {
			return fmt.Errorf("end date is not in the format YYYY-MM-DD")
		}
		return nil
	},
	Run: func(cmd *cobra.Command, args []string) {
		timeEntries, err := tmetric.GetAllTimeEntries(cfg, tmetricUsers, startDate, endDate)
		if err != nil {
			_, _ = fmt.Fprint(os.Stderr, err)
			os.Exit(1)
		}
		err = handleEntriesWithoutIssue(timeEntries)
		if err != nil {
			_, _ = fmt.Fprint(os.Stderr, err)
			os.Exit(1)
		}

		// after an update time entries receive a new id, so we need to fetch them again
		timeEntries, err = tmetric.GetAllTimeEntries(cfg, tmetricUsers, startDate, endDate)
		if err != nil {
			_, _ = fmt.Fprint(os.Stderr, err)
			os.Exit(1)
		}
		err = handleEntriesWithoutWorkType(timeEntries)
		if err != nil {
			_, _ = fmt.Fprint(os.Stderr, err)
			os.Exit(1)
		}
	},
}

func init() {
	checkCmd.AddCommand(tmetricCmd)
	firstDayOfMonth := time.Now().Format("2006-01-02")
	firstDayOfMonth = time.Now().AddDate(0, 0, -time.Now().Day()+1).Format("2006-01-02")

	tmetricCmd.Flags().StringVarP(&startDate, "start", "s", firstDayOfMonth, "start date")
	today := time.Now().Format("2006-01-02")
	tmetricCmd.Flags().StringVarP(&endDate, "end", "e", today, "end date")
	tmetricCmd.Flags().StringVarP(
		&userNameFromCmd, "user", "", "", "name of the user whose entries should be checked",
	)
	tmetricCmd.Flags().StringSliceVarP(
		&userNamesFromCmd, "users", "u", []string{}, "name(s) of the user whose entries should be checked",
	)
	tmetricCmd.Flags().BoolVarP(&batchMode, "batch", "b", false, "group time entries by project and assign WP/issue by batch")
}
