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
	"fmt"
	"os"
	"time"

	"github.com/JankariTech/OpenProjectTmetricIntegration/config"
	"github.com/JankariTech/OpenProjectTmetricIntegration/tmetric"
	"github.com/briandowns/spinner"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var cfgFile string
var startDate string
var endDate string
var exportDate string
var userNameFromCmd string
var userNamesFromCmd []string
var cfg *config.Config
var tmetricUser tmetric.User
var tmetricUsers []tmetric.User
var tmetricActor tmetric.User

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "OpenProjectTmetricIntegration",
	Short: "Sync time entries from Tmetric to OpenProject",
	Long:  `With this tool you can check your time entries in Tmetric and sync them to OpenProject.`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		cfg = config.NewConfig()
		tmetricUserMe := tmetric.NewUser()
		tmetricActor = tmetricUserMe
		var err error
		if userNameFromCmd == "" {
			tmetricUser = tmetricUserMe
		} else {
			tmetricUser, err = tmetric.FindUserByName(cfg, tmetricUserMe, userNameFromCmd)
			if err != nil {
				return err
			}
		}

		if len(userNamesFromCmd) == 0 {
			tmetricUsers = append(tmetricUsers, tmetricUserMe)
		} else {
			for _, userName := range userNamesFromCmd {
				tUser, err := tmetric.FindUserByName(cfg, tmetricUserMe, userName)
				if err != nil {
					return err
				}
				tmetricUsers = append(tmetricUsers, tUser)
			}
		}
		return nil
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	// Here you will define your flags and configuration settings.
	// Cobra supports persistent flags, which, if defined here,
	// will be global for your application.

	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.OpenProjectTmetricIntegration.yaml)")
}

// initConfig reads in config file and ENV variables if set.
func initConfig() {
	if cfgFile != "" {
		// Use config file from the flag.
		viper.SetConfigFile(cfgFile)
	} else {
		// Find home directory.
		home, err := os.UserHomeDir()
		cobra.CheckErr(err)

		// Search config in home directory with name ".OpenProjectTmetricIntegration" (without extension).
		viper.AddConfigPath(home)
		viper.SetConfigType("yaml")
		viper.SetConfigName(".OpenProjectTmetricIntegration")
	}

	viper.AutomaticEnv() // read in environment variables that match

	// If a config file is found, read it in.
	if err := viper.ReadInConfig(); err == nil {
		fmt.Fprintln(os.Stderr, "Using config file:", viper.ConfigFileUsed())

	}
}

func newSpinner() *spinner.Spinner {
	return spinner.New(spinner.CharSets[7], 100*time.Millisecond)
}
