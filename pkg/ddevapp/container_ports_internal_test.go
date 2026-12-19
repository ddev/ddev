package ddevapp

import (
	"testing"

	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func TestContainerPortHelpers(t *testing.T) {
	app := &DdevApp{
		Name:          "porttest",
		WebserverType: nodeps.WebserverNginxFPM,
		Database:      DatabaseDesc{Type: nodeps.MariaDB, Version: nodeps.MariaDBDefaultVersion},
	}

	_, err := app.webContainerDirectHTTPPort(nil)
	require.Error(t, err)
	_, err = app.webContainerDirectHTTPSPort(nil)
	require.Error(t, err)
	_, err = app.publishedPortForContainer(nil, "db")
	require.Error(t, err)

	web := &container.Summary{
		Ports: []container.PortSummary{
			{PrivatePort: 80, PublicPort: 32801},
			{PrivatePort: 443, PublicPort: 32802},
		},
	}
	db := &container.Summary{
		Ports: []container.PortSummary{
			{PrivatePort: 3306, PublicPort: 32803},
		},
	}

	port, err := app.webContainerDirectHTTPPort(web)
	require.NoError(t, err)
	require.Equal(t, 32801, port)

	port, err = app.webContainerDirectHTTPSPort(web)
	require.NoError(t, err)
	require.Equal(t, 32802, port)

	port, err = app.publishedPortForContainer(db, "db")
	require.NoError(t, err)
	require.Equal(t, 32803, port)

	genericApp := &DdevApp{
		Name:          "generictest",
		WebserverType: nodeps.WebserverGeneric,
		WebExtraExposedPorts: []WebExposedPort{
			{Name: "app", WebContainerPort: 3000, HTTPPort: 80, HTTPSPort: 443},
		},
	}
	genericWeb := &container.Summary{
		Ports: []container.PortSummary{
			{PrivatePort: 3000, PublicPort: 32900},
		},
	}
	port, err = genericApp.webContainerDirectHTTPPort(genericWeb)
	require.NoError(t, err)
	require.Equal(t, 32900, port)
}

func TestIndexContainersByService(t *testing.T) {
	containers := []container.Summary{
		{ID: "web-1", Labels: map[string]string{"com.docker.compose.service": "web"}},
		{ID: "web-2", Labels: map[string]string{"com.docker.compose.service": "web"}},
		{ID: "db-1", Labels: map[string]string{"com.docker.compose.service": "db"}},
		{ID: "unlabeled"},
	}

	byService := indexContainersByService(containers)
	require.Len(t, byService, 2)
	require.Equal(t, "web-1", byService["web"].ID)
	require.Equal(t, "db-1", byService["db"].ID)
	require.Nil(t, byService["redis"])
}
