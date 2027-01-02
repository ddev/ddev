package ddevapp_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/archive"
	"github.com/ddev/ddev/pkg/config/types"
	"github.com/ddev/ddev/pkg/ddevapp"
	ddevImages "github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/testsetup"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/google/uuid"
	"github.com/moby/moby/client"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	DdevBin   = "ddev"
	TestSites = []testcommon.TestSite{
		// 0: wordpress
		{
			Name:                          "TestPkgWordpress",
			SourceURL:                     "https://wordpress.org/wordpress-6.0.1.tar.gz",
			ArchiveInternalExtractionPath: "wordpress/",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/wordpress5.8.2_files.tar.gz",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/wordpress5.8.2_db.sql.tar.gz",
			Docroot:                       "",
			Type:                          nodeps.AppTypeWordPress,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/readme.html", Expect: "Welcome. WordPress is a very special project to me."},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "this post has a photo"},
			FilesImageURI:                 "/wp-content/uploads/2021/12/DSCF0436-randy-and-nancy-with-traditional-wedding-out-fit-2048x1536.jpg",
		},
		// 1: drupal8
		{
			Name:                          "TestPkgDrupal8",
			Disable:                       true,
			SourceURL:                     "https://ftp.drupal.org/files/projects/drupal-8.9.20.tar.gz",
			ArchiveInternalExtractionPath: "drupal-8.9.20/",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d8_umami.files.tar.gz",
			FilesZipballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d8_umami.files.zip",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d8_umami.sql.tar.gz",
			DBZipURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d8_umami.sql.zip",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeDrupal8,
			Docroot:                       "",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.txt", Expect: "Drupal is an open source content management platform"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/node/2", Expect: "Vegan chocolate and nut brownies"},
			FilesImageURI:                 "/sites/default/files/vegan-chocolate-nut-brownies.jpg",
		},
		// 2: drupal7
		{
			Name:                          "TestPkgDrupal7", // Drupal D7
			SourceURL:                     "https://ftp.drupal.org/files/projects/drupal-7.90.tar.gz",
			ArchiveInternalExtractionPath: "drupal-7.90/",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d7test-7.59.files.tar.gz",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d7test-7.87-db.tar.gz",
			FullSiteTarballURL:            "",
			Docroot:                       "",
			Type:                          nodeps.AppTypeDrupal7,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.txt", Expect: "Drupal is an open source content management platform"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/node/1", Expect: "D7 test project, kittens edition"},
			FilesImageURI:                 "/sites/default/files/field/image/kittens-large.jpg",
			FullSiteArchiveExtPath:        "docroot/sites/default/files",
		},
		// 3: drupal6
		{
			Name:                          "TestPkgDrupal6",
			Disable:                       true,
			SourceURL:                     "https://ftp.drupal.org/files/projects/drupal-6.38.tar.gz",
			ArchiveInternalExtractionPath: "drupal-6.38/",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/drupal6.38_db.tar.gz",
			FullSiteTarballURL:            "",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/drupal6_files.tar.gz",
			Docroot:                       "",
			Type:                          nodeps.AppTypeDrupal6,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/CHANGELOG.txt", Expect: "Drupal 6.38, 2016-02-24"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/node/2", Expect: "This is a story. The story is somewhat shaky"},
			FilesImageURI:                 "/sites/default/files/garland_logo.jpg",
		},
		// 4: backdrop
		{
			Name:                          "TestPkgBackdrop",
			SourceURL:                     "https://github.com/ddev/test-backdrop/archive/refs/tags/1.32.1.tar.gz",
			ArchiveInternalExtractionPath: "test-backdrop-1.32.1/",
			DBTarURL:                      "https://github.com/ddev/test-backdrop/releases/download/1.32.1/db.sql.tar.gz",
			FilesTarballURL:               "https://github.com/ddev/test-backdrop/releases/download/1.32.1/files.tgz",
			FullSiteTarballURL:            "",
			Docroot:                       "",
			Type:                          nodeps.AppTypeBackdrop,
			// Make backdrop use database-config instead of file-based config
			PretestCmd: `printf "\n\$settings['config_active_class'] = 'ConfigDatabaseStorage';
\n\$settings['config_staging_class'] = 'ConfigDatabaseStorage';\n" >> /var/www/html/settings.php`,
			Safe200URIWithExpectation: testcommon.URIWithExpect{URI: "/LICENSE.txt", Expect: "GNU GENERAL PUBLIC LICENSE"},
			DynamicURI:                testcommon.URIWithExpect{URI: "/posts/your-first-post", Expect: "This is your first post! You may edit or delete it."},
			FilesImageURI:             "/files/styles/card/public/field/image/card1-layout.png",
		},
		// 5: typo3
		{
			Name: "TestPkgTypo3",
			// tar -czf .tarballs/typo3v11_source.tgz --exclude=var --exclude=public/fileadmin .
			SourceURL:                     "https://github.com/ddev/test-typo3/archive/refs/tags/v13.4.19.tar.gz",
			ArchiveInternalExtractionPath: "test-typo3-13.4.19/",
			DBTarURL:                      "https://github.com/ddev/test-typo3/releases/download/v13.4.19/typo3.sql.tar.gz",
			FilesTarballURL:               "https://github.com/ddev/test-typo3/releases/download/v13.4.19/files.tgz",
			FullSiteTarballURL:            "",
			Docroot:                       "public",
			Type:                          nodeps.AppTypeTYPO3,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/fileadmin/test.txt", Expect: "junk readme simply for reading"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/testpage", Expect: "This is test text for TestDdevFullSiteSetup"},
			FilesImageURI:                 "/fileadmin/introduction/images/map.png",
		},
		// 6: magento1
		{
			Name:                          "testpkgmagento",
			SourceURL:                     "https://github.com/OpenMage/magento-lts/archive/refs/tags/v20.0.13.tar.gz",
			ArchiveInternalExtractionPath: "magento-lts-20.0.13/",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/TestPkgMagento_db_secure_url.tar.gz",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/magento_upload_files.tgz",
			FullSiteTarballURL:            "",
			Docroot:                       "",
			Type:                          nodeps.AppTypeMagento,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/LICENSE.txt", Expect: `Open Software License ("OSL")`},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "This is a demo store"},
			FilesImageURI:                 "/media/wrapping/Chrysanthemum.jpg",
		},
		// 7: magento2
		// Note that testpkgmagento2 code is enormous and makes this really, really slow.
		// Create a project named testpkgmagento2 and use the magento2 quickstart
		// Look at app/env.php and login at the key given by "backend->frontname" with the admin
		// credentials in the quickstart.
		// Create a product named Unicycle with a picture called unicycle.jpg
		// Full docs and management/upgrade at https://github.com/ddev/test-magento2
		{
			Name: "testpkgmagento2",
			// echo "This is a junk" >pub/junk.txt && tar -czf .tarballs/testpkgmagento2_code_no_media.magento2.4.9.tgz --exclude=.ddev --exclude=var --exclude=pub/media --exclude=.tarballs --exclude=app/etc/env.php .
			SourceURL:                     "https://github.com/ddev/test-magento2/releases/download/2.4.9/testpkgmagento2_code_no_media.magento2.4.9.tgz",
			ArchiveInternalExtractionPath: "",
			// ddev export-db --gzip=false --file=.tarballs/db.sql && tar -czf .tarballs/testpkgmagento2.magento2.4.9.db.tgz -C .tarballs db.sql
			DBTarURL: "https://github.com/ddev/test-magento2/releases/download/2.4.9/testpkgmagento2.magento2.4.9.db.tgz",
			// tar -czf .tarballs/testpkgmagento2_files.magento2.4.9.tgz -C pub/media .
			FilesTarballURL:           "https://github.com/ddev/test-magento2/releases/download/2.4.9/testpkgmagento2_files.magento2.4.9.tgz",
			FullSiteTarballURL:        "",
			Docroot:                   "pub",
			Type:                      nodeps.AppTypeMagento2,
			Safe200URIWithExpectation: testcommon.URIWithExpect{URI: "/junk.txt", Expect: `This is a junk`},
			DynamicURI:                testcommon.URIWithExpect{URI: "/index.php/unicycle.html", Expect: "unicycle"},
			FilesImageURI:             "/media/catalog/product/u/n/unicycle.jpg",
		},
		// 8: drupal9
		{
			Name:                          "TestPkgDrupal9",
			Disable:                       true,
			SourceURL:                     "https://ftp.drupal.org/files/projects/drupal-9.5.10.tar.gz",
			ArchiveInternalExtractionPath: "drupal-9.5.10/",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d9_umami_files.tgz",
			FilesZipballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d9_umami_files.zip",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d9_umami_sql.tar.gz",
			DBZipURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/d9_umami.sql.zip",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeDrupal9,
			Docroot:                       "",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.md", Expect: "Drupal is an open source content management platform"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/node/1", Expect: "Deep mediterranean quiche"},
			FilesImageURI:                 "/sites/default/files/mediterranean-quiche-umami.jpg",
		},
		// 9: laravel
		{
			Name:                          "TestPkgLaravel",
			SourceURL:                     "https://github.com/ddev/test-laravel/archive/refs/tags/12.0.1.0.tar.gz",
			ArchiveInternalExtractionPath: "test-laravel-12.0.1.0/",
			FilesTarballURL:               "",
			FilesZipballURL:               "",
			DBTarURL:                      "https://github.com/ddev/test-laravel/releases/download/12.0.1.0/db.sql.tar.gz",
			DBZipURL:                      "",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeLaravel,
			Docroot:                       "public",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/static/", Expect: "This is a static HTML page"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "Second message"},
			FilesImageURI:                 "/static/sample-1.jpg",
		},
		// 10: shopware6
		{
			Name: "testpkgshopware6",
			// Normal release tarball
			SourceURL:                     "https://github.com/ddev/test-shopware6/archive/refs/tags/v6.7.4.2-1.tar.gz",
			ArchiveInternalExtractionPath: "test-shopware6-6.7.4.2-1/",
			// cd public/media && tar -czf ../../.tarballs/shopware6_files.tgz .
			FilesTarballURL: "https://github.com/ddev/test-shopware6/releases/download/v6.7.4.2-1/shopware6_files.tgz",
			// ddev export-db --gzip=false --file=.tarballs/db.sql && tar -czf .tarballs/shopware6_db.sql.tar.gz -C .tarballs db.sql
			DBTarURL:                  "https://github.com/ddev/test-shopware6/releases/download/v6.7.4.2-1/shopware6_db.sql.tar.gz",
			FullSiteTarballURL:        "",
			Type:                      nodeps.AppTypeShopware6,
			Docroot:                   "public",
			Safe200URIWithExpectation: testcommon.URIWithExpect{URI: "/maintenance.html", Expect: "Our website is currently undergoing maintenance"},
			DynamicURI:                testcommon.URIWithExpect{URI: "/installer", Expect: "00 800 746 7626 0"},
			FilesImageURI:             "/thumbnail/95/f2/b2/1763419228/hq_1280x1280_1280x528.jpg",
		},
		// 11: php
		{
			Name:                          "TestPkgPHP",
			SourceURL:                     "https://github.com/ddev/ddev-test-php-repo/archive/refs/tags/v1.1.0.tar.gz",
			ArchiveInternalExtractionPath: "ddev-test-php-repo-1.1.0/",
			FullSiteTarballURL:            "",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/drupal6_files.tar.gz",
			Docroot:                       "",
			Type:                          nodeps.AppTypePHP,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.txt", Expect: "This is a simple readme."},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/index.php", Expect: "This program makes use of the Zend Scripting Language Engine"},
		},
		// 12: drupal10
		{
			Name:                          "TestPkgDrupal10",
			SourceURL:                     "https://ftp.drupal.org/files/projects/drupal-10.1.6.tar.gz",
			ArchiveInternalExtractionPath: "drupal-10.1.6/",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/drupal10-files.tgz",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/drupal10-alpha6.sql.tar.gz",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeDrupal10,
			Docroot:                       "",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.md", Expect: "Drupal is an open source content management platform"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "This is a test page"},
			FilesImageURI:                 "/sites/default/files/2022-07/Logo.png",
		},
		// 13: craftcms
		// Don’t use the official source file at https://craftcms.com/latest-v4.zip, as the version
		// changes over time meaning that it will get out of sync with the database. Instead, create
		// a project named `testpkgcraftcms` and follow the instructions in the Craft CMS quickstart
		// guide, ensuring that the page at `https://testpkgcraftcms.site.dev` works and displays the
		// text “Thanks for installing Craft CMS”. Since Craft’s public web folder doesn’t contain any
		// static HTML files, you'll need to add one at `web/test.html` that contains the text “Thanks
		// for testing Craft CMS”. Zip it up (as a `.zip` or `.tar.gz` file) in a folder and add the
		// folder name to `ArchiveInternalExtractionPath`. Export the database, compress the file (must
		// be a `.tar.gz` file, `.zip` will NOT work) and add to `DBTarURL`.
		{
			Name:                          "TestPkgCraftCms",
			SourceURL:                     "https://github.com/ddev/test-craftcms/archive/refs/tags/5.8.19.tar.gz",
			ArchiveInternalExtractionPath: "test-craftcms-5.8.19/",
			FilesTarballURL:               "https://github.com/ddev/test-craftcms/releases/download/5.8.19/files.tgz",
			DBTarURL:                      "https://github.com/ddev/test-craftcms/releases/download/5.8.19/db.sql.tar.gz",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeCraftCms,
			Docroot:                       "web",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/test.html", Expect: "Thanks for testing Craft CMS"},
			PretestCmd:                    `craft setup/security-key --interactive=0`,
			UploadDirs:                    []string{"files"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "Thanks for installing Craft CMS"},
			FilesImageURI:                 "/files/happy-brad.jpg",
		},

		// 14: Silverstripe
		{
			Name:                          "TestPkgSilverstripe",
			SourceURL:                     "https://github.com/ddev/test-silverstripe/releases/download/6.2.2/silverstripe-base.tar.gz",
			DBTarURL:                      "https://github.com/ddev/test-silverstripe/releases/download/6.2.2/db.tar.gz",
			ArchiveInternalExtractionPath: "",
			FullSiteTarballURL:            "",
			FilesTarballURL:               "",
			Docroot:                       "public",
			Type:                          nodeps.AppTypeSilverstripe,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/_resources/themes/startup-theme/css/breadcrumbs.css", Expect: "Breadcrumb styles"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "<meta name=\"generator\" content=\"Silverstripe CMS 6.2\">"},
		},
		// 15: CakePHP
		{
			Name:                          "TestPkgCakePHP",
			SourceURL:                     "https://github.com/ddev/test-cakephp/archive/refs/tags/5.0.1.1.tar.gz",
			ArchiveInternalExtractionPath: "test-cakephp-5.0.1.1/",
			FilesTarballURL:               "",
			FilesZipballURL:               "",
			DBTarURL:                      "https://github.com/ddev/test-cakephp/releases/download/5.0.1.1/db.sql.tar.gz",
			DBZipURL:                      "",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeCakePHP,
			Docroot:                       "webroot",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/static/page.html", Expect: "This is a static page"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "CakePHP is able to connect to the database"},
			FilesImageURI:                 "/img/cake.logo.svg",
		},
		// 16: drupal11
		{
			Name:                          "TestPkgDrupal11",
			SourceURL:                     "https://github.com/ddev/test-drupal11/archive/refs/tags/11.3.2.tar.gz",
			ArchiveInternalExtractionPath: "test-drupal11-11.3.2/",
			FilesTarballURL:               "https://github.com/ddev/test-drupal11/releases/download/11.3.2/files.tgz",
			DBTarURL:                      "https://github.com/ddev/test-drupal11/releases/download/11.3.2/db.sql.tar.gz",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeDrupal11,
			Docroot:                       "web",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.md", Expect: "Drupal is an open source content management platform"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "Super easy vegetarian pasta bake TEST PROJECT"},
			FilesImageURI:                 "/sites/default/files/Logo.png",
		},
		// 17: Symfony
		{
			Name:                          "TestPkgSymfony",
			SourceURL:                     "https://github.com/ddev/test-symfony/archive/refs/tags/v2.6.0.tar.gz",
			DBTarURL:                      "https://github.com/ddev/test-symfony/releases/download/v2.6.0/db.sql.tar.gz",
			ArchiveInternalExtractionPath: "test-symfony-2.6.0/",
			Type:                          nodeps.AppTypeSymfony,
			Docroot:                       "public",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/robots.txt", Expect: "User-agent"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "Symfony Demo"},
			FilesImageURI:                 "/apple-touch-icon.png",
		},
		// 18: Sveltekit (Node.js example)
		{
			Name:                          "TestPkgSveltekit",
			SourceURL:                     "https://github.com/ddev/test-sveltekit/archive/refs/tags/v2.16.1.tar.gz",
			ArchiveInternalExtractionPath: "test-sveltekit-2.16.1/",
			Type:                          nodeps.AppTypeGeneric,
			WebserverType:                 nodeps.WebserverGeneric,
			Docroot:                       "",
			PretestCmd:                    "cd /var/www/html && npm i && npm run build",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/about", Expect: "Test page for DDEV"},
			// The dynamic URI here is not quite right, we should be able to curl the game and check things
			DynamicURI:    testcommon.URIWithExpect{URI: "/sverdle", Expect: "How to play"},
			FilesImageURI: "/_app/immutable/assets/svelte-welcome.0pIiHnVF.webp",
		},
		// 19: Node.js example
		{
			Name:                          "TestPkgNodejs",
			SourceURL:                     "https://github.com/ddev/test-nodejs/archive/refs/tags/v0.0.1.tar.gz",
			ArchiveInternalExtractionPath: "test-nodejs-0.0.1/",
			Type:                          nodeps.AppTypeGeneric,
			WebserverType:                 nodeps.WebserverGeneric,
			Docroot:                       "",
			PretestCmd:                    "cd /var/www/html && npm i && npm i express",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/", Expect: "DDEV experimental Node.js"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/greet/TestPkgNodejs", Expect: "Hello, TestPkgNodejs! Hope"},
		},
		// 20: frankenphp
		{
			Name:                          "TestPkgFrankenPHP",
			Disable:                       true,
			SourceURL:                     "https://github.com/ddev/test-frankenphp/archive/refs/tags/11.1.2.tar.gz",
			ArchiveInternalExtractionPath: "test-frankenphp-11.1.2/",
			FilesTarballURL:               "https://github.com/ddev/test-frankenphp/releases/download/11.1.2/files.tgz",
			DBTarURL:                      "https://github.com/ddev/test-frankenphp/releases/download/11.1.2/db.sql.tar.gz",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeDrupal11,
			Docroot:                       "web",
			WebserverType:                 nodeps.WebserverGeneric,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.md", Expect: "Drupal is an open source content management platform"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/node/3", Expect: "Super easy vegetarian pasta bake TEST PROJECT"},
			FilesImageURI:                 "/sites/default/files/Logo.png",
		},
		// 21: CodeIgniter
		{
			Name:                          "TestPkgCodeigniter4",
			SourceURL:                     "https://github.com/ddev/test-codeigniter/archive/refs/tags/0.0.2.tar.gz",
			ArchiveInternalExtractionPath: "test-codeigniter-0.0.2/",
			DBTarURL:                      "https://github.com/ddev/test-codeigniter/releases/download/0.0.2/db.sql.tar.gz",
			Docroot:                       "public",
			Type:                          nodeps.AppTypeCodeIgniter,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/robots.txt", Expect: "User-agent: *"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "Welcome to CodeIgniter"},
		},
		// 22: drupal12
		{
			Name:                          "TestPkgDrupal12",
			SourceURL:                     "https://github.com/ddev/test-drupal12/archive/refs/tags/12.0.1.tar.gz",
			ArchiveInternalExtractionPath: "test-drupal12-12.0.1/",
			FilesTarballURL:               "https://github.com/ddev/test-drupal12/releases/download/12.0.1/files.tgz",
			DBTarURL:                      "https://github.com/ddev/test-drupal12/releases/download/12.0.1/db.sql.tar.gz",
			FullSiteTarballURL:            "",
			Type:                          nodeps.AppTypeDrupal12,
			Docroot:                       "web",
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.md", Expect: "Drupal is an open source content management platform"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/recipes/super-easy-vegetarian-pasta-bake", Expect: "Super easy vegetarian pasta bake TEST PROJECT"},
			FilesImageURI:                 "/sites/default/files/Logo.png",
		},
		// 23: modx (MODX Revolution 3.2.1)
		// Fixture: MODX Revolution 3.2.1-pl (code with core/vendor/ committed, plus
		// db.sql.tar.gz and files.tgz built by its build-fixtures.sh), hosted at
		// https://github.com/ddev/test-modx (ddev-automated-test branch,
		// release v3.2.1). Validated end-to-end with TestDdevFullSiteSetup.
		// A MODX Revolution 2.x fixture can be added the same way.
		{
			Name:                          "TestPkgModx",
			SourceURL:                     "https://github.com/ddev/test-modx/archive/refs/tags/v3.2.1.tar.gz",
			ArchiveInternalExtractionPath: "test-modx-3.2.1/",
			DBTarURL:                      "https://github.com/ddev/test-modx/releases/download/v3.2.1/db.sql.tar.gz",
			FilesTarballURL:               "https://github.com/ddev/test-modx/releases/download/v3.2.1/files.tgz",
			FullSiteTarballURL:            "",
			Docroot:                       "",
			Type:                          nodeps.AppTypeMODX,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/README.md", Expect: "MODX"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "MODX Revolution"},
			FilesImageURI:                 "/assets/uploads/ddev.png",
		},
	}

	FullTestSites = TestSites
)

func init() {
	DdevBin = testsetup.MustResolveDdevBinary()
	if nodeps.IsEnvTrue("DDEV_TEST_NO_BIND_MOUNTS") {
		globalconfig.DdevGlobalConfig.NoBindMounts = true
	}

	globalconfig.EnsureGlobalConfig()
}

func TestMain(m *testing.M) {
	testcommon.ClearDockerEnv()

	// Since this may be the first time DDEV has been used, we need the
	// DDEV network available.
	dockerutil.EnsureDdevNetwork()

	// Avoid having sudo try to add to /etc/hosts.
	// This is normally done by Testsite.Prepare()
	_ = os.Setenv("DDEV_NONINTERACTIVE", "true")
	_ = os.Setenv("MUTAGEN_DATA_DIRECTORY", globalconfig.GetMutagenDataDirectory())
	_ = os.Setenv("DOCKER_CLI_HINTS", "false")

	// If GOTEST_SHORT is an integer, then use it as index for a single usage
	// in the array. Any value can be used, it will default to using the
	// first site in the array.
	gotestShort := os.Getenv("GOTEST_SHORT")
	if gotestShort != "" {
		useSite := 0
		if site, err := strconv.Atoi(gotestShort); err == nil && site >= 0 && site < len(TestSites) {
			useSite = site
		}
		TestSites = []testcommon.TestSite{TestSites[useSite]}
	}

	// testRun is the exit result we'll provide.
	// Start with a clean exit result, it will be changed if we have trouble.
	testRun := 0
	err := globalconfig.ReadGlobalConfig()
	if err != nil {
		output.UserErr.Fatalf("could not read globalconfig: %v", err)
	}

	for i, site := range TestSites {
		if site.Disable {
			continue
		}

		app := &ddevapp.DdevApp{Name: site.Name}
		_ = app.Stop(true, false)
		_ = globalconfig.RemoveProjectInfo(site.Name)

		err := TestSites[i].Prepare()
		if err != nil {
			output.UserErr.Fatalf("Prepare() failed on TestSite.Prepare() site=%s, err=%v", TestSites[i].Name, err)
		}

		switchDir := TestSites[i].Chdir()

		testcommon.ClearDockerEnv()

		app = &ddevapp.DdevApp{}
		err = app.Init(TestSites[i].Dir)
		if err != nil {
			testRun = -1
			output.UserErr.Errorf("TestMain startup: app.Init() failed on site %s in dir %s, err=%v", TestSites[i].Name, TestSites[i].Dir, err)
			continue
		}
		err = ddevapp.PrepDdevDirectory(app)
		if err != nil {
			testRun = -1
			output.UserErr.Errorf("TestMain startup: ddevapp.PrepDdevDirectory() failed on site %s in dir %s, err=%v", TestSites[i].Name, TestSites[i].Dir, err)
			continue
		}
		// Use DDEV binary here because app.WriteConfig() doesn't
		// populate the project .ddev
		err = ddevapp.PopulateExamplesCommandsHomeadditions(app.Name)
		if err != nil {
			testRun = -1
			output.UserErr.Errorf("TestMain startup: ddevapp.PopulateExamplesCommandsHomeadditions() failed on site %s in dir %s, err=%v", TestSites[i].Name, TestSites[i].Dir, err)
			continue
		}
		err = app.WriteConfig()
		if err != nil {
			testRun = -1
			output.UserErr.Errorf("TestMain startup: app.WriteConfig() failed on site %s in dir %s, err=%v", TestSites[i].Name, TestSites[i].Dir, err)
			continue
		}
		// Pre-download any images we may need, to get them out of the way so they don't clutter tests
		_, err = exec.RunHostCommand("sh", "-c", fmt.Sprintf("%s utility download-images >/dev/null", DdevBin))
		if err != nil {
			output.UserErr.Warnf("TestMain startup: failed to ddev utility download-images, site %s in dir %s: %v", TestSites[i].Name, TestSites[i].Dir, err)
		}

		for _, vol := range []string{app.Name + "-mariadb"} {
			err = dockerutil.RemoveVolume(vol)
			if err != nil {
				output.UserErr.Errorf("TestMain startup: Failed to delete volume %s: %v", vol, err)
			}
		}

		switchDir()
	}

	if testRun == 0 {
		output.UserOut.Debugln("Running tests.")
		testRun = m.Run()
	}

	for i, site := range TestSites {
		if site.Disable {
			continue
		}

		testcommon.ClearDockerEnv()

		app := &ddevapp.DdevApp{}

		err := app.Init(site.Dir)
		if err != nil {
			output.UserErr.Fatalf("TestMain shutdown: app.Init() failed on site %s in dir %s, err=%v", TestSites[i].Name, TestSites[i].Dir, err)
		}

		status, _ := app.SiteStatus()
		if status != ddevapp.SiteStopped {
			err = app.Stop(true, false)
			if err != nil {
				output.UserErr.Fatalf("TestMain shutdown: app.Stop() failed on site %s, err=%v", TestSites[i].Name, err)
			}
		}
		site.Cleanup()
	}

	os.Exit(testRun)
}

// TestDdevStart tests the functionality that is called when "ddev start" is executed
func TestDdevStart(t *testing.T) {
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	// Make sure this leaves us in the original test directory
	testDir, _ := os.Getwd()
	//nolint: errcheck
	defer os.Chdir(testDir)

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	runTime := util.TimeTrackC(fmt.Sprintf("%s DdevStart", site.Name))

	err := app.Init(site.Dir)
	assert.NoError(err)

	err = app.Start()
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		assert.False(dockerutil.NetworkExists("ddev-" + app.Name + "_default"))
	})

	// Make sure the -built Docker image exists before stop
	webBuilt := app.WebImage + "-" + site.Name + "-built"
	exists, err := dockerutil.ImageExistsLocally(webBuilt)
	assert.NoError(err)
	assert.True(exists)
	dbBuilt := ddevImages.GetDBImage(app.Database.Type, app.Database.Version) + "-" + site.Name + "-built"
	exists, err = dockerutil.ImageExistsLocally(dbBuilt)
	assert.NoError(err)
	assert.True(exists)

	// Ensure .ddev/.ddev-docker-compose* exists inside .ddev site folder
	composeFile := fileutil.FileExists(app.DockerComposeYAMLPath())
	assert.True(composeFile)

	for _, containerType := range []string{"web", "db"} {
		containerName, err := constructContainerName(containerType, app)
		assert.NoError(err)
		check, err := testcommon.ContainerCheck(containerName, "running")
		assert.NoError(err)
		assert.True(check, "Container check on %s failed", containerType)
	}

	// The web image makes these group-0 writable, and the web user writes them
	// through group_add. #9008 broke this on socktainer unnoticed.
	writableDirs := []string{"/var/log", "/run/php", "/var/run/nginx", "/var/run/supervisor", "/var/run/apache2", "/var/lock/apache2", "/etc/alternatives", "/usr/local/n"}
	for _, dir := range writableDirs {
		_, stderr, err := app.Exec(&ddevapp.ExecOpts{Cmd: fmt.Sprintf("touch %[1]s/ddev-write-test && rm %[1]s/ddev-write-test", dir)})
		require.NoError(t, err, "web user can't write %s, stderr=%s", dir, stderr)
	}

	err = app.Stop(true, false)
	assert.NoError(err)

	// Make sure the -built Docker images do not exist after stop with removeData
	for _, imageName := range []string{webBuilt, dbBuilt} {
		exists, err = dockerutil.ImageExistsLocally(imageName)
		assert.NoError(err)
		assert.False(exists, "image %s should not have existed but still exists (while testing %s)", imageName, app.Name)
	}

	runTime()
	switchDir()

	// Start up TestSites[0] again with a post-start hook
	// When run the first time, it should execute the hook, second time it should not
	err = os.Chdir(site.Dir)
	assert.NoError(err)
	err = app.Init(site.Dir)
	app.Hooks = map[string][]ddevapp.YAMLTask{"post-start": {{"exec": "echo hello"}}}

	assert.NoError(err)
	stdoutFunc, err := util.CaptureOutputToFile()
	assert.NoError(err)
	err = app.Start()
	assert.NoError(err)
	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		assert.False(dockerutil.NetworkExists("ddev-" + app.Name + "_default"))
	})
	out := stdoutFunc()
	assert.Contains(out, "hello\n")

	// Try to start a site of same name at different path
	another := site
	tmpDir := testcommon.CreateTmpDir("another")
	copyDir := filepath.Join(tmpDir, "copy")
	err = fileutil.CopyDir(site.Dir, copyDir)
	assert.NoError(err)
	another.Dir = copyDir

	t.Cleanup(func() {
		_ = os.RemoveAll(copyDir)
	})

	badapp := &ddevapp.DdevApp{}

	err = badapp.Init(copyDir)
	//nolint: errcheck
	defer badapp.Stop(true, false)
	if err == nil {
		logs, logErr := app.CaptureLogs("web", false, "")
		require.Error(t, err, "did not receive err from badapp.Init, logErr=%v, logs:\n======================= logs from app webserver =================\n%s\n============ end logs =========\n", logErr, logs)
	}
	if err != nil {
		assert.Contains(err.Error(), fmt.Sprintf("a project (web container) in running state already exists for %s that was created at %s", TestSites[0].Name, TestSites[0].Dir))
	}

	// Try to start a site of same name at an equivalent but different path. It should work.
	tmpDir, err = testcommon.OsTempDir()
	assert.NoError(err)
	symlink := filepath.Join(tmpDir, fileutil.RandomFilenameBase())
	err = os.Symlink(app.AppRoot, symlink)
	assert.NoError(err)

	t.Cleanup(func() {
		_ = os.Remove(symlink)
	})

	symlinkApp := &ddevapp.DdevApp{}

	err = symlinkApp.Init(symlink)
	assert.NoError(err)
	//nolint: errcheck
	defer symlinkApp.Stop(true, false)
	// Make sure that GetActiveApp() also fails when trying to start app of duplicate name in current directory.
	switchDir = another.Chdir()
	defer switchDir()

	_, err = ddevapp.GetActiveApp("")
	assert.Error(err)
	if err != nil {
		assert.Contains(err.Error(), fmt.Sprintf("a project (web container) in running state already exists for %s that was created at %s", TestSites[0].Name, TestSites[0].Dir))
	}
	testcommon.CleanupDir(another.Dir)
}

// TestDdevStartCustomEntrypoint tests ddev start with customizations in .ddev/web-entrypoint.d
func TestDdevStartCustomEntrypoint(t *testing.T) {
	if nodeps.IsWindows() &&
		(globalconfig.DdevGlobalConfig.IsMutagenEnabled() ||
			nodeps.PerformanceModeDefault == types.PerformanceModeMutagen) {
		t.Skip("Skipping on Windows/Mutagen, it is too slow to app.Start()")
	}
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	site := TestSites[0]
	origDir, _ := os.Getwd()

	runTime := util.TimeTrackC(fmt.Sprintf("%s DdevStart", site.Name))

	err := app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "env.php"))
		_ = fileutil.PurgeDirectory(app.GetConfigPath("web-entrypoint.d"))
		assert.False(dockerutil.NetworkExists("ddev-" + app.Name + "_default"))
	})

	r := nodeps.RandomString(10)
	err = fileutil.TemplateStringToFile(fmt.Sprintf(`touch /var/tmp/%s && export TestDdevStartCustomEntrypoint=%s`, t.Name(), r), nil, app.GetConfigPath(`web-entrypoint.d/first.sh`))
	require.NoError(t, err)
	err = fileutil.TemplateStringToFile(`touch /var/tmp/second`, nil, app.GetConfigPath(`web-entrypoint.d/second.sh`))
	require.NoError(t, err)

	// See if our environment variable can be read via php-fpm
	err = fileutil.TemplateStringToFile(fmt.Sprintf("<?php\n$v = getenv('%s'); echo $v;", t.Name()), nil, filepath.Join(app.AppRoot, app.Docroot, "env.php"))
	require.NoError(t, err)

	err = app.Start()
	require.NoError(t, err)

	stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Cmd: fmt.Sprintf(`ls /var/tmp/%s >/dev/null`, t.Name()),
	})
	require.NoError(t, err, "stdout=%s, stderr=%s", stdout, stderr)

	// Test that the environment variable that we set is now available
	// via php-fpm. It is *not* available in regular shell because it
	// was set in start.sh, whose shell is not inherited this way.
	stdout, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: `curl -s --fail localhost/env.php`,
	})
	require.NoError(t, err, "stdout=%s, stderr=%s", stdout, stderr)
	require.Equal(t, r, stdout)

	stdout, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: `ls /var/tmp/second >/dev/null`,
	})
	require.NoError(t, err, "stdout=%s, stderr=%s", stdout, stderr)

	runTime()
}

// TestDdevStartMultipleHostnames tests start with multiple hostnames
func TestDdevStartMultipleHostnames(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	testcommon.UsesAllTestSites(t)
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}

		runTime := util.TimeTrackC(fmt.Sprintf("%s DdevStartMultipleHostnames", site.Name))
		testcommon.ClearDockerEnv()

		err := app.Init(site.Dir)
		assert.NoError(err)

		// site.Name is explicitly added because if not removed in GetHostNames() it will cause ddev-router failure
		// "a" is repeated for the same reason; a user error of this type should not cause a failure; GetHostNames()
		// should uniqueify them.
		app.AdditionalHostnames = []string{"sub1." + site.Name, "sub2." + site.Name, "subname.sub3." + site.Name, site.Name, site.Name, site.Name}

		// sub1.<sitename>.ddev.site and sitename.ddev.site are deliberately included to prove they don't
		// cause ddev-router failures"
		// Note that these AdditionalFQDNs require sudo privileges, which the test runners
		// don't typically have.
		app.AdditionalFQDNs = []string{"one.example.com", "two.example.com", "a.one.example.com", site.Name + "." + app.ProjectTLD, "sub1." + site.Name + "." + app.ProjectTLD}

		err = app.WriteConfig()
		assert.NoError(err)

		err = app.StartAndWait(5)
		require.NoError(t, err)
		if err != nil && strings.Contains(err.Error(), "db container failed") {
			c, err := app.FindContainerByType("db")
			assert.NoError(err)
			out, err := exec.RunHostCommand("docker", "logs", c.Names[0])
			assert.NoError(err)
			t.Logf("DB Logs after app.Start: \n%s\n== END DB LOGS ==", out)
		}

		// Ensure .ddev/docker-compose*.yaml exists inside .ddev site folder
		composeFile := fileutil.FileExists(app.DockerComposeYAMLPath())
		assert.True(composeFile)

		for _, containerType := range []string{"web", "db"} {
			containerName, err := constructContainerName(containerType, app)
			assert.NoError(err)
			check, err := testcommon.ContainerCheck(containerName, "running")
			assert.NoError(err)
			assert.True(check, "Container check on %s failed", containerType)
		}

		// Some sites, such as TYPO3, keep their static test content in the files tarball.
		// TestPkgPHP has a tarball but, as type php, no upload_dirs to import it into.
		if site.FilesTarballURL != "" && len(app.GetUploadDirs()) > 0 {
			_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
			require.NoError(t, err)
			err = app.ImportFiles("", tarballPath, "")
			require.NoError(t, err)
		}

		httpURLs, _, urls := app.GetAllURLs()
		if globalconfig.GetCAROOT() == "" {
			urls = httpURLs
		}
		t.Logf("Testing these URLs: %v", urls)
		for _, testURL := range urls {
			testcommon.AssertLocalHTTPContent(t, testURL+site.Safe200URIWithExpectation.URI, site.Safe200URIWithExpectation.Expect,
				testcommon.WithMessagef("each configured hostname should serve the static test content"),
			)
		}

		// Multiple projects can't run at the same time with the fqdns, so we need to clean
		// up these for tests that run later.
		app.AdditionalFQDNs = []string{}
		app.AdditionalHostnames = []string{}
		err = app.WriteConfig()
		assert.NoError(err)

		err = app.Stop(true, false)
		assert.NoError(err)

		runTime()
	}
}

// TestDdevStartUnmanagedSettings start and config with disable_settings_management
func TestDdevStartUnmanagedSettings(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if nodeps.PerformanceModeDefault == types.PerformanceModeMutagen ||
		globalconfig.DdevGlobalConfig.IsMutagenEnabled() ||
		nodeps.NoBindMountsDefault {
		t.Skip("Skipping with Mutagen because conflict on settings files")
	}

	assert := asrt.New(t)

	// Make sure this leaves us in the original test directory
	origDir, _ := os.Getwd()

	// Use Drupal9 as it is a good target for Composer failures
	site := FullTestSites[8]
	// We will create directory from scratch, as we'll be removing files and changing it.

	app := &ddevapp.DdevApp{Name: site.Name}
	_ = app.Stop(true, false)

	_ = globalconfig.RemoveProjectInfo(site.Name)
	err := site.Prepare()
	require.NoError(t, err)

	err = app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = app.Stop(true, false)
		_ = os.RemoveAll(site.Dir)
	})

	err = os.Chdir(app.AppRoot)
	assert.NoError(err)

	// Previous tests may have left settings files
	_ = os.Remove(app.SiteSettingsPath)
	_ = os.Remove(app.SiteDdevSettingsFile)

	app.DisableSettingsManagement = true
	err = app.WriteConfig()
	assert.NoError(err)

	// After config, they should still not exist, because we had DisableSettingsManagement
	assert.False(fileutil.FileExists(app.SiteSettingsPath))
	assert.False(fileutil.FileExists(app.SiteDdevSettingsFile))

	err = app.Start()
	assert.NoError(err)

	// After start, they should still not exist, because we had DisableSettingsManagement
	assert.False(fileutil.FileExists(app.SiteSettingsPath))
	assert.False(fileutil.FileExists(app.SiteDdevSettingsFile))

	err = app.Stop(false, false)
	assert.NoError(err)

	app.DisableSettingsManagement = false
	err = app.WriteConfig()
	assert.NoError(err)
	_, err = app.CreateSettingsFile()
	assert.NoError(err)

	err = app.Start()
	assert.NoError(err)

	// Now with DisableSettingsManagement=false, both should exist after config/settings creation
	assert.FileExists(app.SiteSettingsPath)
	assert.FileExists(app.SiteDdevSettingsFile)

	err = os.Remove(filepath.Join(app.SiteSettingsPath))
	assert.NoError(err)
	err = os.Remove(filepath.Join(app.SiteDdevSettingsFile))
	assert.NoError(err)
	// Flush to prevent conflict with Mutagen holding file below
	err = app.MutagenSyncFlush()
	assert.NoError(err)

	assert.False(fileutil.FileExists(app.SiteSettingsPath))
	assert.False(fileutil.FileExists(app.SiteDdevSettingsFile))

	err = app.Start()
	assert.NoError(err)

	// Now with DisableSettingsManagement=false, start should have created both
	assert.FileExists(app.SiteSettingsPath)
	assert.FileExists(app.SiteDdevSettingsFile)
}

// TestDdevNoProjectMount tests running without the app file mount.
func TestDdevNoProjectMount(t *testing.T) {
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	// Make sure this leaves us in the original test directory
	testDir, _ := os.Getwd()
	//nolint: errcheck
	defer os.Chdir(testDir)

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	defer util.TimeTrackC(fmt.Sprintf("%s %s", t.Name(), site.Name))()

	err := app.Init(site.Dir)
	assert.NoError(err)

	if app.IsMutagenEnabled() || nodeps.NoBindMountsDefault {
		t.Skip("Skipping because this doesn't make sense with Mutagen or NoBindMounts")
	}
	app.NoProjectMount = true
	err = app.WriteConfig()
	assert.NoError(err)

	defer func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		app.NoProjectMount = false
		err = app.WriteConfig()
		assert.NoError(err)
	}()

	err = app.Restart()
	assert.NoError(err)

	stdout, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Dir:     "/var/www/html",
		Cmd:     `findmnt -T /var/www/html | awk '$1 != "TARGET" {printf $1}'`,
	})
	assert.NoError(err)
	assert.NotEqual("/var/www/html", stdout)
}

// TestDdevXdebugEnabled tests running with xdebug_enabled = true, etc.
func TestDdevXdebugEnabled(t *testing.T) {
	if nodeps.IsWSL2() && dockerutil.IsDockerDesktop() {
		t.Skip("Skipping on WSL2/Docker Desktop because this test doesn't work although manual testing works")
	}
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	app := &ddevapp.DdevApp{}
	testcommon.ClearDockerEnv()

	// On macOS we want to listen on localhost port, to not trigger
	// a firewall block. On other systems, we listen on all interfaces.
	// Apple container VMs reach the host at the vmnet gateway, not loopback.
	listenPort := ":9003"
	if nodeps.IsMacOS() && !dockerutil.IsAppleContainer() {
		listenPort = "127.0.0.1:9003"
	}

	projDir := testcommon.CreateTmpDir(t.Name())
	app, err := ddevapp.NewApp(projDir, false)
	require.NoError(t, err)

	if app.GetWebserverType() == nodeps.AppTypeGeneric {
		t.Skip("Xdebug is not tested on generic webserver")
	}

	app.Type = nodeps.AppTypePHP
	err = app.WriteConfig()
	require.NoError(t, err)

	// Create the simplest possible PHP file; outputs PHP_IDE_CONFIG value
	// Which should be empty.
	err = fileutil.TemplateStringToFile("<?php\nif (getenv('PHP_IDE_CONFIG') === false) { echo 'PHP_IDE_CONFIG is properly unset'; } else { echo 'PHP_IDE_CONFIG is set'; }\n", nil, filepath.Join(app.AppRoot, "index.php"))
	require.NoError(t, err)

	// If using wsl2-docker-inside, test that we can use IDE inside
	// Unfortunately, this does not test for the common case where the IDE is running on Windows.
	if nodeps.IsWSL2() && !dockerutil.IsDockerDesktop() {
		globalconfig.DdevGlobalConfig.XdebugIDELocation = globalconfig.XdebugIDELocationWSL2
	}

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err := os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(projDir)
		globalconfig.DdevGlobalConfig.XdebugIDELocation = ""
		_ = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
	})
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", app.Name, t.Name()))

	_ = os.Chdir(app.AppRoot)

	testcommon.ClearDockerEnv()

	// Default to testing all versions if GOTEST_SHORT is not set
	phpKeys := nodeps.GetValidPHPVersions()

	exclusions := []string{}
	phpKeys = util.SubtractSlices(phpKeys, exclusions)
	sort.Strings(phpKeys)

	// Test only the default version if GOTEST_SHORT is set
	if testcommon.IsGotestShort(t) {
		phpKeys = []string{nodeps.PHPDefault}
	}

	for _, v := range phpKeys {
		app.PHPVersion = v
		t.Logf("Beginning Xdebug checks with Xdebug php%s\n", v)

		err = app.Restart()
		require.NoError(t, err)

		// Make sure that PHP_IDE_CONFIG did not get accidentally set, which
		// will cause PhpStorm, etc not to auto-configure properly.
		stdout, _, err := app.Exec(&ddevapp.ExecOpts{
			Cmd: "curl -sSfL localhost",
		})
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(stdout, `PHP_IDE_CONFIG is properly unset`), "PHP_IDE_CONFIG was incorrectly set")

		opts := &ddevapp.ExecOpts{
			Service: "web",
			Cmd:     "php --ri xdebug",
		}
		stdout, _, err = app.Exec(opts)
		assert.Error(err)
		assert.Contains(stdout, "Extension 'xdebug' not present")

		// Run with Xdebug enabled
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: "enable_xdebug",
		})
		assert.NoError(err)

		stdout, _, err = app.Exec(opts)
		assert.NoError(err)

		if err != nil {
			t.Errorf("Aborting Xdebug check for php%s: %v", v, err)
			continue
		}

		// Ancient PHP versions get Xdebug 2
		if nodeps.ArrayContainsString([]string{nodeps.PHP56, nodeps.PHP70, nodeps.PHP71}, app.PHPVersion) {
			assert.Contains(stdout, "xdebug support => enabled", "xdebug is not enabled for %s", v)
			assert.Contains(stdout, "xdebug.remote_host => host.docker.internal => host.docker.internal")
		} else { // But most get xdebug 3+
			assert.Contains(stdout, "xdebug.mode => debug,develop => debug,develop", "xdebug is not enabled for %s", v)
			assert.Contains(stdout, "xdebug.client_host => host.docker.internal => host.docker.internal")
		}

		// Start a listener on port 9003 of localhost (where PHPStorm or whatever would listen)
		listener, err := net.Listen("tcp", listenPort)
		require.NoError(t, err)
		time.Sleep(time.Second * 1)

		// Never closed: the accept goroutine can still send after a timeout.
		acceptListenDone := make(chan bool, 1)

		go func() {
			time.Sleep(time.Second)
			t.Logf("Connecting to HTTP URL %s with Xdebug enabled, PHP version=%s time=%v", app.GetWebContainerDirectHTTPURL(), v, time.Now())
			// Curl to the project's index.php or anything else
			out, resp, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL(),
				testcommon.WithTimeout(12*time.Second),
			)
			if err != nil {
				t.Logf("time=%v got resp %v output %s: %v", time.Now(), resp, out, err)
				if resp != nil {
					t.Logf("resp code=%v", resp.StatusCode)
				}
			} else {
				t.Logf("success result of GetLocalHTTPResponse=%s, resp=%v", out, resp)
			}
		}()

		// Accept is blocking, no way to timeout, so use
		// goroutine instead.

		go func() {
			t.Logf("Attempting accept of port 9003 with Xdebug enabled, PHP version=%s time=%v", v, time.Now())

			var conn net.Conn
			var ncOutput string
			// Accept the listen on 9003 coming in from in-container php-xdebug
			// If on WSL2/listener-on-windows we have to use nc.exe as a proxy to listen for us
			if nodeps.IsWSL2() && dockerutil.IsDockerDesktop() {
				t.Logf("running nc.exe to receive Windows-side port 9003 traffic time=%v", time.Now())
				ncOutput, err = exec.RunHostCommand("/mnt/c/ProgramData/chocolatey/bin/nc.exe", "-l", "-w", "1", "-p", "9003")
				if err != nil {
					t.Errorf("unable to run nc.exe on wsl2, output=%s, err=%v", ncOutput, err)
				} else {
					t.Logf("result of nc -l on Windows = %s", ncOutput)
				}
				t.Logf("received ncOutput=%v from nc.exe, time=%v", ncOutput, time.Now())
			} else {
				conn, err = listener.Accept()
				assert.NoError(err)
			}
			if err == nil {
				t.Logf("Completed accept of port 9003 with Xdebug enabled, PHP version=%s, time=%v\n", v, time.Now())
			} else {
				t.Logf("Failed accept on port 9003, err=%v", err)
				acceptListenDone <- true
				return
			}
			// Grab the Xdebug connection start and look in it for "Xdebug"
			b := make([]byte, 650)
			if nodeps.IsWSL2() && dockerutil.IsDockerDesktop() {
				b = []byte(ncOutput)
			} else {
				_, err = bufio.NewReader(conn).Read(b)
				assert.NoError(err)
			}
			lineString := string(b)
			assert.Contains(lineString, "Xdebug")
			assert.Contains(lineString, `xdebug:language_version="`+v)
			acceptListenDone <- true
		}()

		select {
		case <-acceptListenDone:
			listener.Close()
			fmt.Printf("Read from acceptListenDone at %v\n", time.Now())
		case <-time.After(time.Second * 11):
			listener.Close()
			t.Fatalf("Timed out waiting for accept/listen at %v, PHP version %v\n", time.Now(), v)
		}
	}
	runTime()
}

// TestDdevMysqlWorks tests that MySQL client can be run in both containers.
func TestDdevMysqlWorks(t *testing.T) {
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	site := TestSites[0]
	runTime := util.TimeTrackC(fmt.Sprintf("%s DdevMysqlWorks", site.Name))

	err := app.Init(site.Dir)
	assert.NoError(err)

	testcommon.ClearDockerEnv()
	err = app.StartAndWait(0)
	//nolint: errcheck
	defer app.Stop(true, false)
	require.NoError(t, err)

	// Test that MySQL + .my.cnf works on web container
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     fmt.Sprintf(`%s -e 'SELECT USER();' | grep 'root@'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)
	// Test that the 'db' user works
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     fmt.Sprintf(`%s -udb -pdb -e 'SELECT USER();' | grep 'db@'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     fmt.Sprintf(`%s -e 'SELECT DATABASE();' | grep 'db'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)

	// Test that MySQL + .my.cnf works on db container
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -e 'SELECT USER();' | grep 'root@localhost'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)
	// Test that the 'db' user works
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -udb -pdb -e 'SELECT USER();' | grep 'db@localhost'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -e 'SELECT DATABASE();' | grep 'db'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)

	err = app.Stop(true, false)
	assert.NoError(err)

	runTime()
}

// TestStartWithoutDdev makes sure we don't have a regression where lack of .ddev
// causes a panic.
func TestStartWithoutDdevConfig(t *testing.T) {
	// Set up tests and give ourselves a working directory.
	assert := asrt.New(t)
	testDir := testcommon.CreateTmpDir(t.Name())

	// testcommon.Chdir()() and CleanupDir() check their own errors (and exit)
	defer testcommon.CleanupDir(testDir)
	defer testcommon.Chdir(testDir)()

	err := os.MkdirAll(testDir+"/sites/default", 0777)
	assert.NoError(err)
	err = os.Chdir(testDir)
	assert.NoError(err)

	_, err = ddevapp.GetActiveApp("")
	assert.Error(err)
	if err != nil {
		assert.Contains(err.Error(), "could not find a project")
	}
}

// TestGetApps tests the GetActiveProjects function to ensure it accurately returns a list of running applications.
func TestGetApps(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	testcommon.UsesAllTestSites(t)
	assert := asrt.New(t)

	// Start the apps.
	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}

		testcommon.ClearDockerEnv()
		app := &ddevapp.DdevApp{}

		err := app.Init(site.Dir)
		if err != nil {
			assert.NoError(err, "unable to app.Init %s: %v", app.Name, err)
			continue
		}

		err = app.Start()
		if err != nil {
			assert.NoError(err, "unable to app.start %s: %v", app.Name, err)
			continue
		}
	}

	apps := ddevapp.GetActiveProjects()

	for i, testSite := range TestSites {
		if testSite.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", testSite.Name, i)
			continue
		}

		var found bool
		for _, app := range apps {
			if testSite.Name == app.GetName() {
				found = true
				break
			}
		}
		assert.True(found, "Found testSite %s in list", testSite.Name)
	}

	// Now shut down all sites as we expect them to be shut down.
	for _, site := range TestSites {
		if site.Disable {
			continue
		}

		testcommon.ClearDockerEnv()
		app := &ddevapp.DdevApp{}

		err := app.Init(site.Dir)
		if err != nil {
			assert.NoError(err, "unable to app.Init %s: %v", app.Name, err)
			continue
		}

		err = app.Stop(true, false)
		if err != nil {
			assert.NoError(err, "unable to app.Stop %s: %v", app.Name, err)
			continue
		}
	}
}

// TestDdevImportDB tests the functionality that is called when "ddev import-db" is executed
func TestDdevImportDB(t *testing.T) {
	testcommon.SkipIfGotestShort(t)
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}
	origDir, _ := os.Getwd()

	// Use drupal12 so that the hash_salt check runs wherever this test does
	site := FullTestSites[22]
	// TestMain prepares only one site when GOTEST_SHORT is set
	if site.Dir == "" || !fileutil.FileExists(site.Dir) {
		_ = (&ddevapp.DdevApp{Name: site.Name}).Stop(true, false)
		_ = globalconfig.RemoveProjectInfo(site.Name)

		err := site.Prepare()
		require.NoError(t, err)
		t.Cleanup(site.Cleanup)
	}

	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		runTime()
		err = app.Stop(true, false)
		assert.NoError(err)
		app.Hooks = nil
		app.Database.Type = nodeps.MariaDB
		app.Database.Version = nodeps.MariaDBDefaultVersion
		err = app.WriteConfig()
		assert.NoError(err)
		_ = os.Remove(filepath.Join(app.AppRoot, "hello-pre-import-db-"+app.Name))
		_ = os.Remove(filepath.Join(app.AppRoot, "hello-post-import-db-"+app.Name))
		for _, dbType := range []string{nodeps.Postgres, nodeps.MariaDB} {
			err = dockerutil.RemoveVolume(app.Name + "-" + dbType)
			require.NoError(t, err)
		}
	})

	c := make(map[string]string)

	for _, dbType := range []string{nodeps.MariaDB, nodeps.Postgres} {
		err = app.Stop(true, false)
		require.NoError(t, err)

		app.Database = ddevapp.DatabaseDesc{
			Type:    dbType,
			Version: nodeps.MariaDBDefaultVersion,
		}
		if dbType == nodeps.Postgres {
			app.Database.Version = nodeps.PostgresDefaultVersion
		}
		err = app.WriteConfig()
		assert.NoError(err)

		err = app.Start()
		require.NoError(t, err)

		c[nodeps.MariaDB] = fmt.Sprintf(`%s -N -e 'DROP DATABASE IF EXISTS test;'`, app.GetDBClientCommand())
		c[nodeps.Postgres] = `echo "SELECT 'DROP DATABASE test' WHERE EXISTS (SELECT FROM pg_database WHERE datname = 'test')\gexec" | psql -v ON_ERROR_STOP=1 -d postgres`
		out, stderr, err := app.Exec(&ddevapp.ExecOpts{
			Service: "db",
			Cmd:     c[dbType],
		})
		assert.NoError(err, "out=%s, stderr=%s", out, stderr)

		app.Hooks = map[string][]ddevapp.YAMLTask{"post-import-db": {{"exec-host": "touch hello-post-import-db-" + app.Name}}, "pre-import-db": {{"exec-host": "touch hello-pre-import-db-" + app.Name}}}

		// Test simple db loads.
		for _, file := range []string{"users.sql", "users.mysql", "users.sql.gz", "users.sql.bz2", "users.sql.xz", "users.mysql.gz", "users.mysql.bz2", "users.mysql.xz", "users.sql.tar", "users.mysql.tar", "users.sql.tar.gz", "users.sql.tar.bz2", "users.sql.tar.xz", "users.mysql.tar.gz", "users.mysql.tar.xz", "users.sql.tgz", "users.mysql.tgz", "users.sql.zip", "users.mysql.zip", "users.sql.zst", "users.mysql.zst", "users.sql.tar.zst", "users.mysql.tar.zst", "users_with_USE_statement.sql"} {
			p := filepath.Join(origDir, "testdata", t.Name(), dbType, file)
			if !fileutil.FileExists(p) {
				t.Logf("skipping %s because it does not exist", p)
				continue
			}
			err = app.ImportDB(p, "", false, false, "db")
			assert.NoError(err, "Failed to app.ImportDB path: %s err: %v", p, err)
			if err != nil {
				continue
			}

			c[nodeps.MariaDB] = fmt.Sprintf(`set -eu -o pipefail; %s -N -e 'SHOW TABLES;' | cat`, app.GetDBClientCommand())
			c[nodeps.Postgres] = `set -eu -o pipefail; psql -t -v ON_ERROR_STOP=1 db -c '\dt' |awk -F' *\| *' '{ if (NF>2) print $2 }' `
			// There should be exactly the one "users" table for each of these files
			out, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     c[dbType],
			})
			assert.NoError(err)
			assert.Equal("users\n", out, "Failed to find users table for file %s, stdout='%s', stderr='%s'", file, out, stderr)

			c[nodeps.MariaDB] = fmt.Sprintf(`set -eu -o pipefail; %s -N -e 'SHOW DATABASES;' | egrep -v "^(information_schema|performance_schema|mysql|sys)$"`, app.GetDBClientCommand())
			c[nodeps.Postgres] = `set -eu -o pipefail; psql -t -c "SELECT datname FROM pg_database;" | egrep -v "template?|postgres"`

			// Verify that no extra database was created
			out, stderr, err = app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     c[dbType],
			})
			assert.NoError(err)
			out = strings.Trim(out, " \n")
			assert.Equal("db", out, "found extra database, file=%s dbType=%s dbVersion=%s out=%s, stderr=%s", file, dbType, app.Database.Version, out, stderr)
		}

		// Test that the settings file has correct hash_salt format
		settingsHashSalt, err := fileutil.FgrepStringInFile(app.SiteDdevSettingsFile, "settings['hash_salt']")
		assert.NoError(err)
		assert.True(settingsHashSalt)

		err = app.Stop(true, false)
		require.NoError(t, err)
	}

	for _, dbType := range []string{nodeps.MariaDB, nodeps.Postgres} {
		err = app.Stop(true, false)
		app.Database = ddevapp.DatabaseDesc{Type: dbType, Version: nodeps.MariaDBDefaultVersion}
		if dbType == nodeps.Postgres {
			app.Database.Version = nodeps.PostgresDefaultVersion
		}
		err = app.WriteConfig()
		require.NoError(t, err)
		err = app.Start()
		require.NoError(t, err)

		for _, db := range []string{"db", "extradb"} {
			// Import from stdin, make sure that works
			inputFile := filepath.Join(origDir, "testdata", t.Name(), dbType, "stdintable.sql")
			f, err := os.Open(inputFile)
			require.NoError(t, err)
			// nolint: errcheck
			defer f.Close()
			savedStdin := os.Stdin
			os.Stdin = f
			err = app.ImportDB("", "", false, false, db)
			os.Stdin = savedStdin
			assert.NoError(err)

			c[nodeps.MariaDB] = fmt.Sprintf(`%s -N %s -e "SHOW DATABASES LIKE '%s'; SELECT COUNT(*) from stdintable"`, app.GetDBClientCommand(), db, db)
			c[nodeps.Postgres] = fmt.Sprintf(`psql -t -d %s -c "SELECT datname FROM pg_database WHERE datname='%s' ;" && psql -t -d %s -c "SELECT COUNT(*) from stdintable"`, db, db, db)

			out, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     c[dbType],
			})
			assert.NoError(err, "db=%s dbType=%s stdout=%s, stderr=%s", db, dbType, out, stderr)
			out = strings.ReplaceAll(out, "\n", "")
			out = strings.ReplaceAll(out, " ", "")
			out = strings.Trim(out, " \n")
			assert.Equal(fmt.Sprintf("%s2", db), out)

			// --no-drop from stdin must create a missing target database too.
			nodropDB := db + "_stdin_nodrop"
			_, err = f.Seek(0, io.SeekStart)
			require.NoError(t, err)
			os.Stdin = f
			err = app.ImportDB("", "", false, true, nodropDB)
			os.Stdin = savedStdin
			require.NoError(t, err, "stdin import with noDrop into new database %s failed for %s", nodropDB, dbType)
			c[nodeps.MariaDB] = fmt.Sprintf(`%s -N %s -e "SELECT COUNT(*) from stdintable"`, app.GetDBClientCommand(), nodropDB)
			c[nodeps.Postgres] = fmt.Sprintf(`psql -t -d %s -c "SELECT COUNT(*) from stdintable"`, nodropDB)
			out, stderr, err = app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     c[dbType],
			})
			require.NoError(t, err, "db=%s dbType=%s stdout=%s, stderr=%s", nodropDB, dbType, out, stderr)
			require.Equal(t, "2", strings.TrimSpace(out))

			// Import 2-user users.sql into users table
			sqlPath := filepath.Join(origDir, "testdata", t.Name(), dbType, "users.sql")
			err = app.ImportDB(sqlPath, "", false, false, db)
			assert.NoError(err)
			c[nodeps.MariaDB] = fmt.Sprintf(`echo "SELECT * FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = '%s';" | %s -N %s`, db, app.GetDBClientCommand(), db)
			c[nodeps.Postgres] = fmt.Sprintf(`bash -c "echo '\dt' | psql -t -d %s | awk 'NF > 1'"`, db)
			out, stderr, err = app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     c[dbType],
			})
			assert.NoError(err, "db=%s, dbType=%s, out=%s, stderr=%s", db, dbType, out, stderr)
			out = strings.Trim(out, "\n")
			lines := strings.Split(out, "\n")
			assert.Len(lines, 1)

			// Import 1-user sql (users_just_one table) and make sure only one table is left there
			sqlPath = filepath.Join(origDir, "testdata", t.Name(), dbType, "oneuser.sql")
			err = app.ImportDB(sqlPath, "", false, false, db)
			assert.NoError(err)
			out, _, err = app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     c[dbType],
			})
			assert.NoError(err)
			out = strings.Trim(out, "\n")
			lines = strings.Split(out, "\n")
			assert.Len(lines, 1)
			assert.Contains(out, "users_just_one")

			// This import-on-top-of-existing-file can't work on PostgreSQL
			if dbType != nodeps.Postgres {
				// Import 2-user users.sql again, but with nodrop=true
				// We should end up with 2 tables now
				sqlPath = filepath.Join(origDir, "testdata", t.Name(), dbType, "users.sql")
				err = app.ImportDB(sqlPath, "", false, true, db)
				assert.NoError(err)
				out, _, err = app.Exec(&ddevapp.ExecOpts{
					Service: "db",
					Cmd:     c[dbType],
				})
				assert.NoError(err)
				out = strings.Trim(out, "\n")
				lines = strings.Split(out, "\n")
				assert.Len(lines, 2)
			}
		}
	}

	err = app.Stop(true, false)
	require.NoError(t, err)
	for _, dbType := range []string{nodeps.Postgres, nodeps.MariaDB} {
		err = dockerutil.RemoveVolume(app.Name + "-" + dbType)
		assert.NoError(err)
	}
	app.Database = ddevapp.DatabaseDesc{Type: nodeps.MariaDB, Version: nodeps.MariaDBDefaultVersion}
	err = app.WriteConfig()
	require.NoError(t, err)
	err = app.Start()
	require.NoError(t, err)

	// Test COLLATE handling: modern collations should be replaced, legacy should be preserved
	dbType := nodeps.MariaDB
	var out, stderr string
	// Test modern collations (should be replaced with utf8mb4_unicode_ci)
	modernCollationsFile := filepath.Join(origDir, "testdata", t.Name(), dbType, "modern_collations.sql")
	err = app.ImportDB(modernCollationsFile, "", false, false, "db")
	assert.NoError(err, "Failed to import modern_collations.sql")

	// Verify modern MariaDB 11.x collation was replaced
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e "SHOW CREATE TABLE modern_mariadb\G" db | grep -i collate`, app.GetDBClientCommand()),
	})
	assert.NoError(err, "Failed to check modern_mariadb collation, stderr=%s", stderr)
	assert.NotContains(out, "utf8mb4_uca1400_ai_ci", "Modern MariaDB collation should have been replaced")
	assert.Contains(out, "utf8mb4_unicode_520_ci", "Modern MariaDB collation should be replaced with utf8mb4_unicode_520_ci")

	// Verify modern MySQL 8.0+ collation was replaced
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e "SHOW CREATE TABLE modern_mysql\G" db | grep -i collate`, app.GetDBClientCommand()),
	})
	assert.NoError(err, "Failed to check modern_mysql collation, stderr=%s", stderr)
	assert.NotContains(out, "utf8mb4_0900_ai_ci", "Modern MySQL collation should have been replaced")
	assert.Contains(out, "utf8mb4_unicode_520_ci", "Modern MySQL collation should be replaced with utf8mb4_unicode_520_ci")

	// Test legacy collations (should be preserved as-is)
	legacyCollationsFile := filepath.Join(origDir, "testdata", t.Name(), dbType, "legacy_collations.sql")
	err = app.ImportDB(legacyCollationsFile, "", false, false, "db")
	assert.NoError(err, "Failed to import legacy_collations.sql")

	// Verify legacy collations were preserved
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e "SHOW CREATE TABLE legacy_collations\G" db`, app.GetDBClientCommand()),
	})
	assert.NoError(err, "Failed to check legacy_collations table, stderr=%s", stderr)
	assert.Contains(out, "ascii_general_ci", "Legacy ascii_general_ci collation should be preserved")
	assert.Contains(out, "utf8mb4_general_ci", "Legacy utf8mb4_general_ci collation should be preserved")
	assert.Contains(out, "utf8mb4_unicode_ci", "Legacy utf8mb4_unicode_ci collation should be preserved")
	assert.Contains(out, "latin1_swedish_ci", "Legacy latin1_swedish_ci collation should be preserved")

	// Test database that has SQL DDL in the content to make sure nothing gets corrupted.
	// Make sure database "test" does not exist initially
	dbType = nodeps.MariaDB
	c[nodeps.MariaDB] = fmt.Sprintf(`%s -N -e 'DROP DATABASE IF EXISTS test;'`, app.GetDBClientCommand())
	c[nodeps.Postgres] = `echo "SELECT 'DROP DATABASE test' WHERE EXISTS (SELECT FROM pg_database WHERE datname = 'test')\gexec" | psql -v ON_ERROR_STOP=1 -d postgres`
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     c[dbType],
	})
	assert.NoError(err, "out=%s, stderr=%s", out, stderr)

	_, _, err = app.Exec(&ddevapp.ExecOpts{Service: "db", Cmd: fmt.Sprintf(`%s -N -e 'DROP TABLE IF EXISTS wp_posts;'`, app.GetDBClientCommand())})
	require.NoError(t, err)
	file := "posts_with_ddl_content.sql"
	sqlPath := filepath.Join(origDir, "testdata", t.Name(), "mariadb", file)
	err = app.ImportDB(sqlPath, "", false, false, "db")
	require.NoError(t, err, "Failed to app.ImportDB path: %s err: %v", sqlPath, err)
	checkImportDBImports(t, app)

	// Now test the same when importing from stdin, same file
	_, _, err = app.Exec(&ddevapp.ExecOpts{Service: "db", Cmd: fmt.Sprintf(`%s -N -e 'DROP TABLE wp_posts;'`, app.GetDBClientCommand())})
	require.NoError(t, err)
	f, err := os.Open(sqlPath)
	require.NoError(t, err)
	defer f.Close()
	oldStdin := os.Stdin
	t.Cleanup(func() {
		os.Stdin = oldStdin
	})
	os.Stdin = f
	err = app.ImportDB("", "", false, false, "db")
	require.NoError(t, err, "Failed to app.ImportDB path: %s err: %v", sqlPath, err)
	os.Stdin = oldStdin
	checkImportDBImports(t, app)

	// Verify that the count of tables is exactly what it should be, that nothing was lost in the
	// import due to embedded DDL statements.
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e 'SELECT COUNT(*) FROM wp_posts;'`, app.GetDBClientCommand()),
	})
	assert.NoError(err, "out=%s, stderr=%s", out, stderr)
	assert.Equal("181\n", out)

	// Verify that collation names in data content are preserved (not replaced)
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e 'SELECT post_content FROM wp_posts WHERE ID=1;'`, app.GetDBClientCommand()),
	})
	assert.NoError(err, "out=%s, stderr=%s", out, stderr)
	assert.Contains(out, "COLLATE utf8mb4_uca1400_ai_ci", "Data content should preserve original collation names")
	assert.Contains(out, "COLLATE=utf8mb4_0900_ai_ci", "Data content should preserve original collation names with =")

	// Test that invalid SQL is properly detected and reported
	// This verifies the PIPESTATUS check catches mysql/mariadb errors
	invalidSQLFile := filepath.Join(origDir, "testdata", t.Name(), "mariadb", "invalid.sql")
	err = app.ImportDB(invalidSQLFile, "", false, false, "db")
	assert.Error(err, "Expected import of invalid.sql to fail")
	assert.Contains(err.Error(), "failed to import database", "Error should mention import failure")

	// Verify the table from before the error was created, but table after error was not
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e 'SHOW TABLES LIKE "test_table";'`, app.GetDBClientCommand()),
	})
	assert.NoError(err, "out=%s, stderr=%s", out, stderr)
	assert.Contains(out, "test_table", "Table before error should have been created")

	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e 'SHOW TABLES LIKE "should_not_exist";'`, app.GetDBClientCommand()),
	})
	assert.NoError(err, "out=%s, stderr=%s", out, stderr)
	assert.NotContains(out, "should_not_exist", "Table after error should not have been created")

	// Test invalid SQL via stdin as well
	invalidFile, err := os.Open(invalidSQLFile)
	require.NoError(t, err)
	oldStdin = os.Stdin
	os.Stdin = invalidFile
	err = app.ImportDB("", "", false, false, "db")
	os.Stdin = oldStdin
	invalidFile.Close()
	assert.Error(err, "Expected stdin import of invalid SQL to fail")
	assert.Contains(err.Error(), "failed to import database", "Stdin import error should mention import failure")

	// Now check standard archive imports
	if site.DBTarURL != "" {
		_, cachedArchive, err := testcommon.GetCachedArchive(site.Name, site.Name+"_siteTarArchive", "", site.DBTarURL)
		require.NoError(t, err)
		_ = os.Remove(filepath.Join(app.AppRoot, "hello-pre-import-db-"+app.Name))
		_ = os.Remove(filepath.Join(app.AppRoot, "hello-post-import-db-"+app.Name))
		assert.NoFileExists(filepath.Join(app.AppRoot, "hello-pre-import-db-"+app.Name))
		assert.NoFileExists(filepath.Join(app.AppRoot, "hello-post-import-db-"+app.Name))

		err = app.ImportDB(cachedArchive, "", false, false, "db")
		assert.NoError(err)
		assert.FileExists(filepath.Join(app.AppRoot, "hello-pre-import-db-"+app.Name))
		assert.FileExists(filepath.Join(app.AppRoot, "hello-post-import-db-"+app.Name))
		_ = os.Remove(filepath.Join(app.AppRoot, "hello-pre-import-db-"+app.Name))
		_ = os.Remove(filepath.Join(app.AppRoot, "hello-post-import-db-"+app.Name))
	}

	if site.DBZipURL != "" {
		_, cachedArchive, err := testcommon.GetCachedArchive(site.Name, site.Name+"_siteZipArchive", "", site.DBZipURL)

		require.NoError(t, err)
		err = app.ImportDB(cachedArchive, "", false, false, "db")
		assert.NoError(err)
	}

	if site.FullSiteTarballURL != "" {
		_, cachedArchive, err := testcommon.GetCachedArchive(site.Name, site.Name+"_FullSiteTarballURL", "", site.FullSiteTarballURL)
		require.NoError(t, err)

		err = app.ImportDB(cachedArchive, "data.sql", false, false, "db")
		assert.NoError(err, "Failed to find data.sql at root of tarball %s", cachedArchive)
	}
}

func checkImportDBImports(t *testing.T, app *ddevapp.DdevApp) {
	assert := asrt.New(t)

	// There should be exactly the one wp_posts table for this file
	out, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e 'SHOW TABLES;' | cat`, app.GetDBClientCommand()),
	})
	assert.NoError(err)
	assert.Equal("wp_posts\n", out)

	// Verify that no additional database was created (this one has a CREATE DATABASE statement)
	out, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -N -e 'SHOW DATABASES;' | egrep -v "^(information_schema|performance_schema|mysql|sys)$"`, app.GetDBClientCommand()),
	})
	assert.NoError(err)
	assert.Equal("db\n", out)
}

// TestDdevAllDatabases tests db import/export/snapshot/restore/start with supported database versions
func TestDdevAllDatabases(t *testing.T) {
	testcommon.SkipIfGotestShort(t)
	assert := asrt.New(t)

	dbVersions := nodeps.GetValidDatabaseVersions()

	if dockerutil.IsPodman() || dockerutil.IsDockerRootless() {
		// Works locally but fails in CI.
		// [ERROR] Could not create unix socket lock file /var/run/mysqld/mysqld.sock.lock.
		exclusions := []string{"mysql:5.7"}
		dbVersions = util.SubtractSlices(dbVersions, exclusions)
		t.Logf("Using limited set of database servers because IsPodman or IsDockerRootless (%v)", dbVersions)
	}

	app := &ddevapp.DdevApp{}
	origDir, _ := os.Getwd()

	site := TestSites[0]
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)

	err = app.Stop(true, false)
	require.NoError(t, err)

	// Existing DB type in volume should be empty
	dbType, err := app.GetExistingDBType()
	assert.NoError(err)
	assert.Equal("", strings.Trim(dbType, " \n\r\t"))

	// Make sure there isn't an old db laying around
	_ = dockerutil.RemoveVolume(app.Name + "-mariadb")
	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.RemoveAll(app.GetConfigPath("db_snapshots"))
		assert.NoError(err)

		// Make sure we leave the config.yaml in expected state
		app.Database.Type = nodeps.MariaDB
		app.Database.Version = nodeps.MariaDBDefaultVersion
		err = app.WriteConfig()
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})

	for _, dbTypeVersion := range dbVersions {
		t.Logf("Testing db server functionality of %s", dbTypeVersion)
		parts := strings.Split(dbTypeVersion, ":")
		dbType := parts[0]
		dbVersion := parts[1]
		require.Len(t, parts, 2)

		err = app.Stop(true, false)
		require.NoError(t, err)
		app.Database.Type = dbType
		app.Database.Version = dbVersion
		err = app.WriteConfig()
		require.NoError(t, err)

		startErr := app.Start()
		if startErr != nil {
			stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     `ls -lR /var/lib/mysql`,
			})
			t.Logf("status of /var/lib/mysql; err=%v, stdout=%s\nstderr=%s", err, stdout, stderr)
			logs, _ := app.CaptureLogs("db", false, "50")
			assert.NoError(startErr, "failed to start %s:%s, dblogs=\n=========\n%s\n=========\n", dbType, dbVersion, logs)
			err = app.Stop(true, false)
			assert.NoError(err)
			t.Errorf("Continuing/skippping %s due to app.Start() failure %v", dbVersion, startErr)
			continue
		}

		inVolumeDBType, err := app.GetExistingDBType()
		assert.NoError(err)
		assert.Equal(dbTypeVersion, inVolumeDBType)

		// The db_mariadb_version.txt file does not exist on PostgreSQL
		if dbType != nodeps.Postgres {
			// Make sure the version of db running matches expected
			containerDBVersion, _, _ := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     "cat /var/lib/mysql/db_mariadb_version.txt",
			})
			assert.Equal(dbType+"_"+dbVersion, strings.Trim(containerDBVersion, "\n\r "))

			// Make sure default charset is utf8mb4
			charSet, _, _ := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     fmt.Sprintf(`%s -n -e "SELECT @@character_set_database;"`, app.GetDBClientCommand()),
			})
			assert.Equal("@@character_set_database\nutf8mb4", strings.Trim(charSet, "\n\r "))
		}

		importPath := filepath.Join(origDir, "testdata", t.Name(), dbType, "users.sql")
		err = app.ImportDB(importPath, "", false, false, "db")
		if err != nil {
			assert.NoError(err, "failed to import %s on %s:%s", importPath, dbType, dbVersion)
			continue
		}

		// A MariaDB dump starts with a sandbox directive the MySQL client rejects.
		if dbType == nodeps.MySQL && dbVersion == nodeps.MySQL80 {
			f, err := os.Open(filepath.Join(origDir, "testdata", t.Name(), dbType, "sandbox.sql"))
			require.NoError(t, err)
			savedStdin := os.Stdin
			os.Stdin = f
			err = app.ImportDB("", "", false, true, "db")
			os.Stdin = savedStdin
			_ = f.Close()
			require.NoError(t, err, "stdin import of sandbox.sql failed on %s:%s", dbType, dbVersion)
			out, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     fmt.Sprintf(`%s -N db -e "SELECT COUNT(*) FROM sandboxtable"`, app.GetDBClientCommand()),
			})
			require.NoError(t, err, "stderr=%s", stderr)
			require.Equal(t, "2", strings.TrimRight(out, "\r\n"))

			f, err = os.Open(filepath.Join(origDir, "testdata", t.Name(), dbType, "create_database_multiline.sql"))
			require.NoError(t, err)
			os.Stdin = f
			err = app.ImportDB("", "", false, true, "db")
			os.Stdin = savedStdin
			_ = f.Close()
			require.NoError(t, err, "stdin import of create_database_multiline.sql failed on %s:%s", dbType, dbVersion)
		}

		_ = os.Mkdir("tmp", 0777)
		err = fileutil.PurgeDirectory("tmp")
		assert.NoError(err)

		// Test that we can export-db to a gzipped file
		err = app.ExportDB("tmp/users1.sql.gz", "gzip", "db")
		assert.NoError(err)

		// Validate contents
		err = archive.Ungzip("tmp/users1.sql.gz", "tmp")
		assert.NoError(err)
		stringFound, _, err := fileutil.GrepStringInFile("tmp/users1.sql", "CREATE TABLE.*users")
		assert.NoError(err)
		assert.True(stringFound)

		err = app.MutagenSyncFlush()
		assert.NoError(err)
		err = fileutil.PurgeDirectory("tmp")
		assert.NoError(err)

		// Export to an ungzipped file and validate
		err = app.ExportDB("tmp/users2.sql", "", "db")
		assert.NoError(err)

		err = app.MutagenSyncFlush()
		assert.NoError(err)

		// Validate contents
		stringFound, _, err = fileutil.GrepStringInFile("tmp/users2.sql", "CREATE TABLE.*users")
		assert.NoError(err)
		assert.True(stringFound)

		err = fileutil.PurgeDirectory("tmp")
		assert.NoError(err)

		// Capture to stdout without gzip compression
		// CaptureStdOut() doesn't work on Windows.
		if !nodeps.IsWindows() {
			stdout := util.CaptureStdOut()
			err = app.ExportDB("", "", "db")
			assert.NoError(err)
			out := stdout()
			assert.Regexp(regexp.MustCompilePOSIX("CREATE TABLE.*users"), out)
		}

		snapshotName := dbType + "_" + dbVersion + "_" + fileutil.RandomFilenameBase()
		fullSnapshotName, err := app.Snapshot(snapshotName, false)
		if err != nil {
			dumpDir := fmt.Sprintf("~/%s-broken-%s", t.Name(), util.RandString(5))
			_, _ = exec.RunHostCommand(`bash`, `-c`, fmt.Sprintf("cp -r %s %s", app.AppRoot, dumpDir))
			t.Logf("project was in %s, copying to %s", app.AppRoot, dumpDir)
			t.Fatalf("could not create snapshot %s for %s: %v output=%v, saved approot=%s", snapshotName, dbTypeVersion, err, fullSnapshotName, dumpDir)
		}

		snapshotPath, err := ddevapp.GetSnapshotFileFromName(fullSnapshotName, app)
		assert.NoError(err)
		fi, err := os.Stat(app.GetConfigPath(filepath.Join("db_snapshots", snapshotPath)))
		require.NoError(t, err)
		// Make sure there's something in the snapshot
		assert.Greater(fi.Size(), int64(1000), "Snapshot %s for %s may be empty: %v", fi.Name(), dbTypeVersion, fi)

		// Delete the user in the database so we can later verify snapshot restore
		c := map[string]string{
			nodeps.MySQL:    `echo "DELETE FROM users;" | mysql`,
			nodeps.MariaDB:  fmt.Sprintf(`echo "DELETE FROM users;" | %s`, app.GetDBClientCommand()),
			nodeps.Postgres: `echo "DELETE FROM users;" | psql`,
		}
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: "db",
			Cmd:     c[dbType],
		})
		assert.NoError(err)

		err = app.RestoreSnapshot(fullSnapshotName, false)
		assert.NoError(err, "could not restore snapshot %s for %s: %v", fullSnapshotName, dbTypeVersion, err)
		if err != nil {
			_ = app.Stop(true, false)
			continue
		}

		if dbType != nodeps.Postgres {
			// Make sure the version of db running matches expected
			containerDBVersion, _, err := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     "cat /var/lib/mysql/db_mariadb_version.txt",
			})
			assert.NoError(err)
			assert.Equal(dbType+"_"+dbVersion, strings.Trim(containerDBVersion, "\n\r "))
		}

		if dbType == nodeps.MariaDB || dbType == nodeps.MySQL {
			// Make sure overriding configuration works
			out, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     fmt.Sprintf(`%s -sN -e "SELECT @@global.time_zone"`, app.GetDBClientCommand()),
			})
			assert.NoError(err)
			assert.Equal("SYSTEM\n", out, "out: %s, stderr: %s", out, stderr)

			err = os.MkdirAll(app.GetConfigPath("mysql"), 0750)
			require.NoError(t, err)
			err = os.WriteFile(app.GetConfigPath("mysql/override_param_test.cnf"), []byte("[mysqld]\n default-time-zone = \"+08:00\""), 0666)
			require.NoError(t, err)
			err = app.Restart()
			require.NoError(t, err)
			out, stderr, err = app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     fmt.Sprintf(`%s -sN -e "SELECT @@global.time_zone"`, app.GetDBClientCommand()),
			})
			assert.NoError(err)
			assert.Equal("+08:00\n", out, "out: %s, stderr: %s", out, stderr, "did not find expected timezone value on %v", dbTypeVersion)
			// Delete override file for next dbType test
			err = os.Remove(app.GetConfigPath("mysql/override_param_test.cnf"))
			require.NoError(t, err)
		}

		c = map[string]string{
			nodeps.MySQL:    `echo "SELECT COUNT(*) FROM users;" | mysql -N`,
			nodeps.MariaDB:  fmt.Sprintf(`echo "SELECT COUNT(*) FROM users;" | %s -N`, app.GetDBClientCommand()),
			nodeps.Postgres: `echo "SELECT COUNT(*) FROM users;" | psql -t`,
		}
		out, _, err := app.Exec(&ddevapp.ExecOpts{
			Service: "db",
			Cmd:     c[dbType],
		})
		assert.NoError(err)
		out = strings.Trim(out, "\n\r ")
		assert.Equal("2", out)

		// Seeding a fresh database volume from a snapshot, both from the reserved
		// `seed` name and from an explicitly named one. MariaDB/MySQL 5.5 can't
		// make the zstd snapshots this relies on.
		if dbVersion != "5.5" {
			// db currently has the 2-row "users" table from the snapshot restore
			// above. Snapshotting it and then wiping the db volume and restarting
			// should bring the same data back, ahead of the empty starter database.
			for _, seedName := range []string{ddevapp.SeedSnapshotName, "explicit-seed"} {
				_, err = app.Snapshot(seedName, false)
				require.NoError(t, err, "could not create '%s' snapshot for %s", seedName, dbTypeVersion)
			}

			for _, seedFlag := range []string{"", "explicit-seed"} {
				err = app.Stop(true, false)
				require.NoError(t, err)
				app.SeedSnapshot = seedFlag
				err = app.Start()
				require.NoError(t, err, "failed to start %s with --seed-snapshot=%s", dbTypeVersion, seedFlag)

				out, _, err = app.Exec(&ddevapp.ExecOpts{
					Service: "db",
					Cmd:     c[dbType],
				})
				assert.NoError(err)
				out = strings.Trim(out, "\n\r ")
				assert.Equal("2", out, "--seed-snapshot=%s did not seed a fresh db volume for %s", seedFlag, dbTypeVersion)
			}
			app.SeedSnapshot = ""

			// `seed` is a reserved name; clear it so the next dbTypeVersion
			// iteration can create its own.
			err = os.RemoveAll(app.GetConfigPath("db_snapshots"))
			assert.NoError(err)
		}

		err = app.Stop(true, false)
		assert.NoError(err)
	}
	runTime()
}

// TestGetDBDumpCommand checks the mysqldump/mariadb-dump flags chosen for each
// database type/version, in particular the MySQL 9.5+ gating for
// --set-gtid-purged and --no-tablespaces.
func TestGetDBDumpCommand(t *testing.T) {
	app := &ddevapp.DdevApp{}

	for _, tt := range []struct {
		dbType   string
		dbVer    string
		expected string
	}{
		{nodeps.MySQL, nodeps.MySQL80, "mysqldump --single-transaction"},
		{nodeps.MySQL, nodeps.MySQL84, "mysqldump --single-transaction"},
		{nodeps.MySQL, "9.4", "mysqldump --single-transaction"},
		{nodeps.MySQL, "9.5", "mysqldump --single-transaction --set-gtid-purged=OFF --no-tablespaces"},
		{nodeps.MySQL, nodeps.MySQL97, "mysqldump --single-transaction --set-gtid-purged=OFF --no-tablespaces"},
		{nodeps.MariaDB, nodeps.MariaDB104, "mysqldump --single-transaction"},
		{nodeps.MariaDB, nodeps.MariaDB105, "mariadb-dump --single-transaction"},
		{nodeps.MariaDB, nodeps.MariaDB1011, "mariadb-dump --single-transaction"},
	} {
		app.Database = ddevapp.DatabaseDesc{Type: tt.dbType, Version: tt.dbVer}
		require.Equal(t, tt.expected, app.GetDBDumpCommand(), "dbType=%s dbVer=%s", tt.dbType, tt.dbVer)
	}
}

// TestDdevExportDB tests the functionality that is called when "ddev export-db" is executed.
//
// Each database type gets one plain-text export, which exercises that type's
// actual dump command (mariadb-dump w/ its tail workaround, mysqldump, or
// pg_dump) and validates the resulting content. Compression formats,
// overwrite-of-existing-file behavior, stdout export, and the multi-database
// export/import chain are engine-agnostic, so they're only exercised once
// (on MariaDB) rather than once per database type.
func TestDdevExportDB(t *testing.T) {
	testcommon.SkipIfGotestShort(t)
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}
	testDir, _ := os.Getwd()

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	runTime := util.TimeTrackC(fmt.Sprintf("%s DdevExportDB", site.Name))

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		app.Database = ddevapp.DatabaseDesc{Type: nodeps.MariaDB, Version: nodeps.MariaDBDefaultVersion}
		err = app.WriteConfig()
		assert.NoError(err)
	})

	dbVersions := map[string]string{
		nodeps.MariaDB:  nodeps.MariaDBDefaultVersion,
		nodeps.MySQL:    nodeps.MySQL84,
		nodeps.Postgres: nodeps.PostgresDefaultVersion,
	}

	for _, dbType := range []string{nodeps.MariaDB, nodeps.MySQL, nodeps.Postgres} {
		err = app.Stop(true, false)
		require.NoError(t, err)
		app.Database = ddevapp.DatabaseDesc{
			Type:    dbType,
			Version: dbVersions[dbType],
		}
		err = app.WriteConfig()
		require.NoError(t, err)
		err = app.Start()
		require.NoError(t, err)

		importPath := filepath.Join(testDir, "testdata", t.Name(), dbType, "users.sql")
		err = app.ImportDB(importPath, "", false, false, "db")
		require.NoError(t, err)

		_ = os.Mkdir("tmp", 0777)
		// Most likely reason for failure is it exists, so let that go
		err = fileutil.PurgeDirectory("tmp")
		assert.NoError(err)

		// Test that we can export-db to a plain file. This exercises this
		// dbType's actual dump command.
		err = app.ExportDB("tmp/users1.sql", "", "db")
		assert.NoError(err)

		// The users1.sql should be something over 2K
		// and should finish with "Dump completed on"
		f, err := os.Stat("tmp/users1.sql")
		assert.NoError(err)
		assert.Greater(f.Size(), int64(2000))
		l, err := readFileTail("tmp/users1.sql", 120)
		assert.NoError(err)
		assert.Contains(l, "ump complete")

		stringFound, err := fileutil.FgrepStringInFile("tmp/users1.sql", "Table structure for table `users`")
		assert.NoError(err)
		if !stringFound {
			stringFound, err = fileutil.FgrepStringInFile("tmp/users1.sql", "Name: users; Type: TABLE")
			assert.NoError(err)
		}
		assert.True(stringFound, "expected dump content not found for dbType=%s", dbType)

		// The remaining checks below (compression formats, overwrite behavior,
		// stdout export, multi-database chain) don't depend on the database
		// engine, so only run them once.
		if dbType == nodeps.MariaDB {
			// Copy the (larger) users1.sql to users1.sql.gz so we can overwrite it
			// and come out with a totally valid new file. Copy is used here instead
			// of mv/rename because of Windows issues.
			err = fileutil.CopyFile("tmp/users1.sql", "tmp/users1.sql.gz")
			assert.NoError(err)

			// Test that we can export-db to an existing gzipped file
			err = app.ExportDB("tmp/users1.sql.gz", "gzip", "db")
			assert.NoError(err)

			// The new gzipped file should be less than 1K
			f, err = os.Stat("tmp/users1.sql.gz")
			assert.NoError(err)
			assert.Less(f.Size(), int64(1500))

			// Validate contents
			err = archive.Ungzip("tmp/users1.sql.gz", "tmp")
			assert.NoError(err)
			stringFound, err = fileutil.FgrepStringInFile("tmp/users1.sql", "Table structure for table `users`")
			assert.NoError(err)
			assert.True(stringFound)

			// Simple export-and-validate to various types of compression
			cTypes := map[string]string{
				"gzip":  "gz",
				"bzip2": "bz2",
				"xz":    "xz",
				"zstd":  "zst",
			}
			for cType, ext := range cTypes {
				err = app.ExportDB("tmp/users1.sql."+ext, cType, "db")
				assert.NoError(err)
				switch cType {
				case "gzip":
					err = archive.Ungzip("tmp/users1.sql."+ext, "tmp")
					assert.NoError(err)
				case "bzip2":
					err = archive.UnBzip2("tmp/users1.sql."+ext, "tmp")
					assert.NoError(err)
				case "xz":
					err = archive.UnXz("tmp/users1.sql."+ext, "tmp")
					assert.NoError(err)
				case "zstd":
					err = archive.UnZstd("tmp/users1.sql."+ext, "tmp")
					assert.NoError(err)
				}

				stringFound, err = fileutil.FgrepStringInFile("tmp/users1.sql", "Table structure for table `users`")
				assert.NoError(err)
				assert.True(stringFound, "expected info not found %s (%s)", cType, "tmp/users1.sql")
			}

			// Flush needs to be complete before purge or may conflict with Mutagen on windows
			err = app.MutagenSyncFlush()
			assert.NoError(err)
			err = fileutil.PurgeDirectory("tmp")
			assert.NoError(err)

			// Capture to stdout without gzip compression
			stdout := util.CaptureStdOut()
			err = app.ExportDB("", "", "db")
			assert.NoError(err)
			o := stdout()
			assert.Regexp(regexp.MustCompile("CREATE TABLE.*users"), o)

			// Export an alternate database
			err = app.ImportDB(importPath, "", false, false, "anotherdb")
			require.NoError(t, err, `unable to ImportDB(%s, "", false, false anotherdb) with dbType=%s`, importPath, dbType)
			err = app.ExportDB("tmp/anotherdb.sql.gz", "gzip", "anotherdb")
			require.NoError(t, err, `dbType=%v: unable to ExportDB("/tmp/anotherdb.sql.gz", "gzip"", "anotherdb")`, dbType)
			anotherdbPath := "tmp/anotherdb.sql.gz"
			err = app.ImportDB(anotherdbPath, "", false, false, "thirddb")
			require.NoError(t, err, `dbType=%v: unable to importDB importPath=%s targetDB=thirddb`, dbType, anotherdbPath)

			out, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Service: "db",
				Cmd:     fmt.Sprintf(`echo "SELECT COUNT(*) FROM users;" | %s -N thirddb`, app.GetDBClientCommand()),
			})
			assert.NoError(err, "stdout=%s stderr=%s", out, stderr)
			out = strings.Trim(out, "\n")
			out = strings.Trim(out, " ")
			assert.Equal("2", out)
		}

		err = app.Stop(true, false)
		assert.NoError(err)
	}

	runTime()
}

// TestWebserverMariaMySQLDBClient tests functionality of mysql/mariadb
// database clients in the ddev-webserver
func TestWebserverMariaMySQLDBClient(t *testing.T) {
	testcommon.SkipIfGotestShort(t)

	assert := asrt.New(t)

	serverVersions := []string{"mysql:5.7", "mysql:8.0", "mysql:8.4", "mysql:9.7", "mariadb:10.11", "mariadb:10.6", "mariadb:11.4", "mariadb:11.8", "mariadb:12.3"}

	if dockerutil.IsPodman() || dockerutil.IsDockerRootless() {
		// Works locally but fails in CI.
		// mysql:5.7 error
		// [ERROR] Could not create unix socket lock file /var/run/mysqld/mysqld.sock.lock.
		// mariadb:10.4 error
		// [ERROR] Can't start server : Bind on unix socket: Permission denied
		// [ERROR] Do you already have another mysqld server running on socket: /var/run/mysqld/mysqld.sock ?
		exclusions := []string{"mysql:5.7", "mariadb:10.4"}
		serverVersions = util.SubtractSlices(serverVersions, exclusions)
	}

	app := &ddevapp.DdevApp{}
	origDir, _ := os.Getwd()

	site := TestSites[0]
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)

	err = app.Stop(true, false)
	require.NoError(t, err)

	// Existing DB type in volume should be empty
	dbType, err := app.GetExistingDBType()
	assert.NoError(err)
	assert.Equal("", strings.Trim(dbType, " \n\r\t"))

	// Make sure there isn't an old db laying around
	_ = dockerutil.RemoveVolume(app.Name + "-mariadb")
	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.RemoveAll(app.GetConfigPath("db_snapshots"))
		assert.NoError(err)
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "users.sql"))
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "dbdump.sql"))
		// Make sure we leave the config.yaml in expected state
		app.Database.Type = nodeps.MariaDB
		app.Database.Version = nodeps.MariaDBDefaultVersion
		err = app.WriteConfig()
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})

	for _, dbTypeVersion := range serverVersions {
		t.Logf("Testing mysql/mariadb client functionality of %s", dbTypeVersion)
		parts := strings.Split(dbTypeVersion, ":")
		dbType := parts[0]
		dbVersion := parts[1]
		require.Len(t, parts, 2)

		err = app.Stop(true, false)
		require.NoError(t, err)
		app.Database.Type = dbType
		app.Database.Version = dbVersion
		err = app.WriteConfig()
		require.NoError(t, err)

		// After stop, ports may not be properly released yet on Lima-based systems
		if dockerutil.IsRancherDesktop() || dockerutil.IsColima() || dockerutil.IsLima() {
			time.Sleep(time.Second * 2)
		}
		startErr := app.Start()
		if startErr != nil {
			existingContainers, _ := exec.RunHostCommand("docker", "ps", "-a")
			existingProjects, _ := exec.RunHostCommand("ddev", "list")
			require.NoError(t, startErr, "failed to start %s:%s, existing projects:'%s', existing containers=%s", dbType, dbVersion, existingProjects, existingContainers)
		}
		// Check legacy mysql commands (suppress deprecation warnings)
		for _, tool := range []string{"mysql", "mysqladmin", "mysqldump"} {
			cmd := tool + " --version 2>/dev/null"
			stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Cmd: cmd,
			})
			require.NoError(t, err, "%s --version with dbTypeVersion=%s, stdout=%s, stderr=%s", tool, dbTypeVersion, stdout, stderr)
			parts := strings.Fields(stdout)
			require.True(t, len(parts) > 5)
			expectedClientVersion := dbVersion

			// Search for CHANGE_MARIADB_CLIENT to update related code.
			if dbType == nodeps.MariaDB {
				// For MariaDB, we have installed the 11.8 client by default.
				// But for anything below 10.11 we install the 10.11 client.
				expectedClientVersion = "10.11"
				// Add MariaDB versions that can have their own client here:
				switch dbVersion {
				case nodeps.MariaDB114:
					expectedClientVersion = "11.4"
				case nodeps.MariaDB118:
					expectedClientVersion = "11.8"
				case nodeps.MariaDB123:
					expectedClientVersion = "12.3"
				}
			}
			// Output might be "mysql  Ver 8.0.36 for Linux on aarch64 (Source distribution)"
			// Or "mysql  Ver 14.14 Distrib 5.7.44, for Linux (aarch64) using  EditLine wrapper"
			require.True(t, strings.HasPrefix(parts[4], expectedClientVersion) || strings.HasPrefix(parts[2], expectedClientVersion), "tool='%s' dbType='%s' dbVersion='%s' should have dbVersion='%s' as prefix but received stdout='%s'", tool, dbType, dbVersion, expectedClientVersion, strings.TrimSpace(stdout))
		}

		// For MariaDB 10.5+, also check that canonical mariadb commands exist
		if dbType == nodeps.MariaDB {
			isNewMariaDB, _ := util.SemverValidate(">= 10.5", dbVersion)
			if isNewMariaDB {
				for _, tool := range []string{"mariadb", "mariadb-admin", "mariadb-dump"} {
					cmd := tool + " --version"
					stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
						Cmd: cmd,
					})
					require.NoError(t, err, "failed to execute %s in db container: stderr=%s", cmd, stderr)
					parts := strings.Split(stdout, " ")
					require.GreaterOrEqual(t, len(parts), 5, "malformed --version response, stdout='%s'", stdout)
				}
			}
		}

		importPath := filepath.Join(origDir, "testdata", t.Name(), dbType, "users.sql")
		err = fileutil.CopyFile(importPath, filepath.Join(app.AppRoot, "users.sql"))
		require.NoError(t, err)
		err = app.MutagenSyncFlush()
		require.NoError(t, err)
		stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
			Cmd: fmt.Sprintf(`%s db < users.sql`, app.GetDBClientCommand()),
		})
		require.NoError(t, err, "mysql/mariadb db <users.sql failed: stdout=%s, stderr=%s", stdout, stderr)

		stdout, stderr, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: fmt.Sprintf(`%s db > dbdump.sql`, app.GetDBDumpCommand()),
		})
		require.NoError(t, err, "mysqldump failed, stdout=%s, stderr=%s", stdout, stderr)

		err = app.MutagenSyncFlush()
		require.NoError(t, err)

		found, err := fileutil.FgrepStringInFile(filepath.Join(app.AppRoot, "dbdump.sql"), `!999999\- enable the sandbox mode`)
		require.NoError(t, err)
		if dbType == nodeps.MariaDB {
			require.True(t, found, "expected sandbox directive not found %s (%s)", dbType, "tmp/users1.sql")
		}
		if dbType == nodeps.MySQL {
			require.False(t, found, "expected sandbox directive found inappropriately in %s (%s)", dbType, "tmp/users1.sql")
		}

		stdout, stderr, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: fmt.Sprintf(`%s db < dbdump.sql`, app.GetDBClientCommand()),
		})
		require.NoError(t, err, "mysql/mariadb db </tmp/users.sql failed: stdout=%s, stderr=%s", stdout, stderr)

		stdout, _, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: fmt.Sprintf(`%s -B --skip-column-names -e "SELECT COUNT(*) FROM users;"`, app.GetDBClientCommand()),
		})
		require.NoError(t, err)
		stdout = strings.Trim(stdout, "\n")
		require.Equal(t, "2", stdout)
	}
	runTime()
}

// TestWebserverPostgresDBClient tests functionality of Postgres
// database clients in the ddev-webserver
func TestWebserverPostgresDBClient(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	assert := asrt.New(t)

	serverVersions := []string{"postgres:19", "postgres:18", "postgres:17", "postgres:16"}

	app := &ddevapp.DdevApp{}
	origDir, _ := os.Getwd()

	site := TestSites[0]
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)

	err = app.Stop(true, false)
	require.NoError(t, err)

	// Existing DB type in volume should be empty
	dbType, err := app.GetExistingDBType()
	assert.NoError(err)
	assert.Equal("", strings.Trim(dbType, " \n\r\t"))

	// Make sure there isn't an old database volume laying around
	_ = dockerutil.RemoveVolume(app.Name + "-postgres")
	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.RemoveAll(app.GetConfigPath("db_snapshots"))
		assert.NoError(err)
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "users.sql"))
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "dbdump.sql"))
		// Make sure we leave the config.yaml in expected state
		app.Database.Type = nodeps.MariaDB
		app.Database.Version = nodeps.MariaDBDefaultVersion
		err = app.WriteConfig()
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})

	for _, dbTypeVersion := range serverVersions {
		t.Logf("Testing postgres client functionality of %s", dbTypeVersion)
		parts := strings.Split(dbTypeVersion, ":")
		dbType := parts[0]
		dbVersion := parts[1]
		require.Len(t, parts, 2)

		err = app.Stop(true, false)
		require.NoError(t, err)
		app.Database.Type = dbType
		app.Database.Version = dbVersion
		err = app.WriteConfig()
		require.NoError(t, err)

		startErr := app.Start()
		require.NoError(t, startErr)

		for _, tool := range []string{"psql", "pg_dump", "pg_restore"} {
			cmd := tool + " --version"
			stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Cmd: cmd,
			})
			require.NoError(t, err, "%s --version with dbTypeVersion=%s, stdout=%s, stderr=%s", tool, dbTypeVersion, stdout, stderr)
			parts := strings.Fields(stdout)
			expectedClientVersion := dbVersion
			require.True(t, len(parts) >= 3, "parts is %v but expected 3+ parts")

			// Output might be "pg_restore (PostgreSQL) 16.3 (Debian 16.3-1.pgdg120+1)"
			// Or for postgres 9: "pg_dump (PostgreSQL) 9.6.24"
			require.True(t, strings.HasPrefix(parts[2], expectedClientVersion), "tool='%s' dbType='%s' dbVersion='%s' should have dbVersion='%s' as prefix but received stdout='%s'", tool, dbType, dbVersion, expectedClientVersion, strings.TrimSpace(stdout))
		}

		importPath := filepath.Join(origDir, "testdata", t.Name(), dbType, "users.sql")
		err = fileutil.CopyFile(importPath, filepath.Join(app.AppRoot, "users.sql"))
		require.NoError(t, err)
		err = app.MutagenSyncFlush()
		require.NoError(t, err)
		stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
			Cmd: "psql -d db -f users.sql",
		})
		require.NoError(t, err, "psql -d db -f users.sql failed: stdout=%s, stderr=%s", stdout, stderr)

		stdout, stderr, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: "pg_dump db > dbdump.sql",
		})
		require.NoError(t, err, "pg_dump failed, stdout=%s, stderr=%s", stdout, stderr)

		err = app.MutagenSyncFlush()
		require.NoError(t, err)

		stdout, _, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: `psql -d db -tA -c "SELECT COUNT(*) FROM users;"`,
		})
		require.NoError(t, err)
		stdout = strings.Trim(stdout, "\n")
		require.Equal(t, "2", stdout)
	}
	runTime()
}

// readLastLine opens the fileName listed and returns the last
// maxBytes bytes of the file
func readFileTail(fileName string, maxBytes int64) (string, error) {
	file, err := os.Open(fileName)
	if err != nil {
		return "", err
	}
	defer file.Close()

	stat, err := os.Stat(fileName)
	if err != nil {
		return "", err
	}

	// Read the last maxBytes or the entire file if it's smaller
	bytesToRead := min(stat.Size(), maxBytes)

	buf := make([]byte, bytesToRead)
	start := stat.Size() - bytesToRead
	_, err = file.ReadAt(buf, start)
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

// TestDdevFullSiteSetup tests a full import-db and import-files and then looks to see if
// we have a spot-test success hit on a URL
func TestDdevFullSiteSetup(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	if nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") && (nodeps.IsWindows() || dockerutil.IsColima() || dockerutil.IsLima() || dockerutil.IsRancherDesktop()) {
		t.Skip("Skipping on Windows/Lima/Colima/Rancher as this is tested adequately elsewhere")
	}
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}
		switchDir := site.Chdir()
		defer switchDir()
		runTime := util.TimeTrackC(fmt.Sprintf("%s DdevFullSiteSetup", site.Name))
		t.Logf("== BEGIN TestDdevFullSiteSetup for %s (%d)\n", site.Name, i)
		testcommon.ClearDockerEnv()
		err := app.Init(site.Dir)
		assert.NoError(err)

		err = app.Stop(true, false)
		require.NoError(t, err)

		// TestPkgPHP uses mostly stuff from Drupal6, but we'll set the type to php
		if site.Name == "TestPkgPHP" {
			app.Type = nodeps.AppTypePHP
			app.UploadDirs = []string{"files"}
			err = os.MkdirAll(app.GetHostUploadDirFullPath(), 0755)
			assert.NoError(err)
		}

		// Load files if provided
		if site.FilesTarballURL != "" {
			_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
			require.NoError(t, err)
			err = app.ImportFiles("", tarballPath, "")
			assert.NoError(err)
		}

		// Running WriteConfig assures that settings.ddev.php gets written
		// so Drupal 8 won't try to set things unwriteable
		err = app.WriteConfig()
		assert.NoError(err)

		restoreOutput := util.CaptureUserOut()
		err = app.Start()
		assert.NoError(err)
		out := restoreOutput()
		assert.NotContains(out, "Unable to create settings file")
		assert.NotContains(out, "Unable to start web_extra_daemons")

		// Validate Mailpit is working and "connected"
		mailpitAPIURL := "http://" + app.GetHostname() + ":" + app.GetMailpitHTTPPort() + "/api/v1/messages"
		testcommon.AssertLocalHTTPContent(t, mailpitAPIURL, `"total":0`,
			testcommon.WithMessagef("Mailpit API should be connected and report zero messages initially"),
		)

		settingsLocation, err := app.DetermineSettingsPathLocation()
		assert.NoError(err)

		switch app.Type {
		case nodeps.AppTypeCraftCms, nodeps.AppTypeCodeIgniter, nodeps.AppTypeShopware6, nodeps.AppTypeSymfony:
			// Skip the check for the above types because they use app.SiteSettingsPath differently
		default:
			assert.Equal(filepath.Dir(settingsLocation), filepath.Dir(app.SiteSettingsPath))
		}
		if nodeps.ArrayContainsString([]string{"drupal6", "drupal7"}, app.Type) {
			assert.FileExists(filepath.Join(filepath.Dir(app.SiteSettingsPath), "drushrc.php"))
		}

		if site.DBTarURL != "" {
			_, cachedArchive, err := testcommon.GetCachedArchive(site.Name, site.Name+"_siteTarArchive", "", site.DBTarURL)
			if err != nil {
				assert.NoError(err)
				continue
			}
			err = app.ImportDB(cachedArchive, "", false, false, "db")
			if err != nil {
				assert.NoError(err, "failed to import-db with dbtarball %s, app.Type=%s, database=%s", site.DBTarURL, app.Type, app.Database.Type+":"+app.Database.Version)
				continue
			}
		}

		// Test static content.
		if site.Safe200URIWithExpectation.URI != "" {
			testcommon.AssertLocalHTTPContent(t, app.GetPrimaryURL()+site.Safe200URIWithExpectation.URI, site.Safe200URIWithExpectation.Expect,
				testcommon.WithMessagef("project should serve the static test content"),
			)
		}
		// Test dynamic URL + database content.
		rawurl := app.GetPrimaryURL() + site.DynamicURI.URI
		body, resp, err := testcommon.GetLocalHTTPResponse(t, rawurl, testcommon.WithTimeout(120*time.Second))
		assert.NoError(err, "GetLocalHTTPResponse returned err on project=%s rawurl %s, resp=%v: %v", site.Name, rawurl, resp, err)
		if err != nil && strings.Contains(err.Error(), "container ") {
			logs, health, err := ddevapp.GetErrLogsFromApp(app, err)
			assert.NoError(err)
			t.Fatalf("Health:\n%s\n\nLogs after GetLocalHTTPResponse: %s", health, logs)
		}
		assert.Contains(body, site.DynamicURI.Expect, "expected %s on project %s", site.DynamicURI.Expect, site.Name)

		// Load an image from the files section
		if site.FilesImageURI != "" {
			_, resp, err := testcommon.GetLocalHTTPResponse(t, app.GetPrimaryURL()+site.FilesImageURI)
			assert.NoError(err, "failed ImageURI response on project %s", site.Name)
			if err == nil && resp != nil {
				assert.Contains(resp.Header["Content-Type"][0], "image/")
			}
		}

		// Make sure we can do a simple hit against the host-mount of web container.
		testcommon.AssertLocalHTTPContent(t, app.GetWebContainerDirectHTTPURL()+site.Safe200URIWithExpectation.URI, site.Safe200URIWithExpectation.Expect,
			testcommon.WithMessagef("web container host-mount should serve the static test content directly"),
		)

		// Project type 'php' should fail ImportFiles if no upload_dirs is provided
		if app.Type == nodeps.AppTypePHP {
			app.UploadDirs = []string{}
			err = app.WriteConfig()
			assert.NoError(err)
			_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
			if err != nil {
				assert.NoError(err, "GetCachedArchive failed on project %s", site.Name)
				continue
			}
			err = app.ImportFiles("", tarballPath, "")
			assert.Error(err)
			assert.Contains(err.Error(), "upload_dirs is not set", app.Type)
		}

		// We don't want all the projects running at once.
		err = app.Stop(true, false)
		assert.NoError(err)

		runTime()
		switchDir()
	}
	fmt.Print()
}

// TestWriteableFilesDirectory tests to make sure that files created on host are writable on container
// and files created in container are correct user on host.
func TestWriteableFilesDirectory(t *testing.T) {
	if dockerutil.IsRancherDesktop() {
		t.Skip("Skipping on Rancher Desktop, sshfs is too slow")
	}
	origDir, _ := os.Getwd()
	app := &ddevapp.DdevApp{}
	site := TestSites[0]
	runTime := util.TimeTrackC(fmt.Sprintf("%s TestWritableFilesDirectory", site.Name))

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		_ = app.Stop(true, false)
	})
	err = os.Chdir(site.Dir)
	require.NoError(t, err)

	// Not all the example projects have an upload dir, so create it in case
	err = os.MkdirAll(app.GetHostUploadDirFullPath(), 0777)
	require.NoError(t, err)
	err = app.Start()
	require.NoError(t, err)

	uploadDir := app.GetUploadDir()
	require.NotEmpty(t, uploadDir)

	// Use exec to touch a file in the container and see what the result is. Make sure it comes out with ownership
	// making it writeable on the host.
	dirname := fileutil.RandomFilenameBase()
	// Use path.Join for items on th container (linux) and filepath.Join for items on the host.
	dirPathFromRoot := path.Join(app.Docroot, uploadDir, dirname)

	err = os.MkdirAll(dirPathFromRoot, 0775)
	require.NoError(t, err)

	baseCreatedOnHostText := "This content in the file was added on the host side\n"
	extraAddedInContainerText := "This content in the file was added inside the container\n"
	fileCreatedOnHost := path.Join(dirPathFromRoot, "file_created_on_host.txt")
	// Create a file in the directory to make sure it syncs
	f, err := os.OpenFile(filepath.FromSlash(fileCreatedOnHost), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0755)
	require.NoError(t, err)
	err = f.Close()
	require.NoError(t, err)
	err = app.MutagenSyncFlush()
	require.NoError(t, err)

	fileCreatedInContainer := path.Join(dirPathFromRoot, "file_created_in_container.txt")
	command := fmt.Sprintf("echo 'content created inside container' >%s", fileCreatedInContainer)
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: command,
	})
	require.NoError(t, err)

	err = app.MutagenSyncFlush()
	require.NoError(t, err)

	// Test if the file created on host has showed up inside container
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: "test -f " + fileCreatedOnHost,
	})
	require.NoError(t, err, "fileCreatedOnHost %s does not exist in container: %v", fileCreatedOnHost, err)

	// Now try to write to the file on the host.
	// os.OpenFile() for append here must succeed.
	f, err = os.OpenFile(filepath.FromSlash(fileCreatedOnHost), os.O_APPEND|os.O_WRONLY, 0660)
	require.NoError(t, err)
	_, err = f.WriteString(baseCreatedOnHostText)
	require.NoError(t, err)
	err = f.Close()
	require.NoError(t, err)

	textExists, err := fileutil.FgrepStringInFile(fileCreatedOnHost, baseCreatedOnHostText)
	require.NoError(t, err)
	require.True(t, textExists, "file on host does not contain text '%s'", baseCreatedOnHostText)

	// For most project types the MutagenSyncFlush is superfluous because
	// the upload_dirs directory here is bind-mounted
	err = app.MutagenSyncFlush()
	require.NoError(t, err)

	// 2024-11-27: It seems that Lima the bind mount isn't exactly synchronous.
	if dockerutil.IsLima() || dockerutil.IsColima() || dockerutil.IsRancherDesktop() || dockerutil.IsPodmanRootlessmacOS() {
		time.Sleep(time.Second * 1)
	}

	// virtiofs (Apple Container) caches file attributes for about a second, so
	// the host's write can show up in the container after a delay.
	var out string
	hostWriteVisible := func(c *asrt.CollectT) {
		o, _, execErr := app.Exec(&ddevapp.ExecOpts{
			Cmd: "cat " + fileCreatedOnHost,
		})
		require.NoError(c, execErr)
		require.Contains(c, o, baseCreatedOnHostText)
		out = o
	}
	if !asrt.EventuallyWithT(t, hostWriteVisible, 5*time.Second, 250*time.Millisecond) {
		logWriteableFilesDiagnostics(t, app, fileCreatedOnHost, dirPathFromRoot, hostWriteVisible)
		require.FailNow(t, "host write to file not visible in container", "file=%s", fileCreatedOnHost)
	}
	t.Logf("Initial fileCreatedOnHost after mutagen sync='%s'", out)

	// Append text inside the container
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: fmt.Sprintf("echo '%s' >> %s", extraAddedInContainerText, fileCreatedOnHost),
	})
	require.NoError(t, err)

	//out, _, err = app.Exec(&ddevapp.ExecOpts{
	//	Cmd: "cat " + fileCreatedOnHost,
	//})
	//require.NoError(t, err)
	//t.Logf("fileCreatedOnHost after addition of in-container content before mutagen sync='%s'", out)

	// For most project types the MutagenSyncFlush is superfluous because
	// the upload_dirs directory here is bind-mounted
	err = app.MutagenSyncFlush()
	require.NoError(t, err)

	out, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: "cat " + fileCreatedOnHost,
	})
	require.NoError(t, err)
	t.Logf("fileCreatedOnHost after addition of in-container content and mutagen sync='%s'", out)

	// grep the file for both the content added on host and that added in container.
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: fmt.Sprintf(`grep "%s" %s && grep "%s" %s`, baseCreatedOnHostText, fileCreatedOnHost, extraAddedInContainerText, fileCreatedOnHost),
	})
	require.NoError(t, err, "grep failed, actual content of file in container was '%s'", out)

	runTime()
}

// discardT lets a diagnostic poll fail without failing the test.
type discardT struct{}

func (discardT) Errorf(string, ...any) {}

// logWriteableFilesDiagnostics logs how the host and the container each see a
// file whose host-side write never showed up in the container. It then checks
// whether listing the directory or waiting longer makes the write appear, to
// tell a slow file-sharing cache from a stuck one.
func logWriteableFilesDiagnostics(t *testing.T, app *ddevapp.DdevApp, file string, dir string, visible func(c *asrt.CollectT)) {
	if fi, err := os.Stat(filepath.FromSlash(file)); err != nil {
		t.Logf("host stat %s: %v", file, err)
	} else {
		t.Logf("host stat %s: size=%d mode=%s mtime=%s", file, fi.Size(), fi.Mode(), fi.ModTime().Format(time.RFC3339Nano))
	}
	content, err := fileutil.ReadFileIntoString(filepath.FromSlash(file))
	t.Logf("host content of %s: %q err=%v", file, content, err)

	containerCmd := func(label string, cmd string) {
		stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{Cmd: cmd})
		t.Logf("container %s (%s):\nstdout=%s\nstderr=%s\nerr=%v", label, cmd, stdout, stderr, err)
	}
	containerCmd("stat", fmt.Sprintf("stat -c 'size=%%s mode=%%A mtime=%%y inode=%%i' %s", file))
	containerCmd("mount", fmt.Sprintf("grep -F \"$(df -P %s | awk 'NR==2{print $6}')\" /proc/self/mountinfo", dir))

	containerCmd("ls after failure", "ls -la --time-style=full-iso "+dir)
	containerCmd("content after ls", "cat "+file)

	start := time.Now()
	if asrt.EventuallyWithT(discardT{}, visible, 30*time.Second, time.Second) {
		t.Logf("host write appeared in container %s after the extra wait", time.Since(start).Round(time.Millisecond))
	} else {
		t.Logf("host write still not visible in container after a further %s", time.Since(start).Round(time.Millisecond))
		containerCmd("stat after extra wait", fmt.Sprintf("stat -c 'size=%%s mtime=%%y' %s", file))
	}
}

// TestDdevImportFilesDir tests that "ddev import-files" can successfully import non-archive directories
func TestDdevImportFilesDir(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	app := &ddevapp.DdevApp{}
	var err error

	// Create a dummy directory to test non-archive imports
	importDir := testcommon.CreateTmpDir(t.Name())
	fileNames := make([]string, 0)
	for range 5 {
		fileName := uuid.New().String()
		fileNames = append(fileNames, fileName)

		fullPath := filepath.Join(importDir, fileName)
		err = os.WriteFile(fullPath, []byte(fileName), 0644)
		assert.NoError(err)
	}

	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}

		if site.FilesTarballURL == "" && site.FilesZipballURL == "" {
			t.Logf("== SKIP TestDdevImportFilesDir for %s (FilesTarballURL and FilesZipballURL are not provided)\n", site.Name)
			continue
		}
		runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))
		t.Logf("== BEGIN TestDdevImportFilesDir for %s\n", site.Name)

		testcommon.ClearDockerEnv()
		err = app.Init(site.Dir)
		if err != nil {
			assert.NoError(err, "failed app.Init for %s, continuing", site.Name)
			continue
		}

		t.Cleanup(func() {
			err = os.Chdir(origDir)
			assert.NoError(err)
			err = app.Stop(true, false)
			assert.NoError(err)
		})
		err = os.Chdir(site.Dir)
		require.NoError(t, err)

		// Function under test
		if app.GetUploadDir() == "" {
			continue
		}
		err = app.ImportFiles("", importDir, "")
		if err != nil {
			assert.NoError(err, "failed importing files directory %s for site %s: %v", importDir, site.Name, err)
			continue
		}

		// Confirm contents of destination dir after import
		absUploadDir := app.GetHostUploadDirFullPath()
		uploadedFilesDirEntrySlice, err := os.ReadDir(absUploadDir)
		assert.NoError(err)

		uploadedFilesMap := map[string]bool{}
		for _, de := range uploadedFilesDirEntrySlice {
			uploadedFilesMap[filepath.Base(de.Name())] = true
		}

		for _, expectedFile := range fileNames {
			assert.True(uploadedFilesMap[expectedFile], "Expected file %s not found for site: %s", expectedFile, site.Name)
		}

		runTime()
	}
}

// TestDdevImportFiles tests the functionality that is called when "ddev import-files" is executed
func TestDdevImportFiles(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	origDir, _ := os.Getwd()
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}

		if site.Type == "php" || (site.FilesTarballURL == "" && site.FilesZipballURL == "" && site.FullSiteTarballURL == "") {
			t.Logf("== SKIP TestDdevImportFiles for %s (FilesTarballURL and FilesZipballURL are not provided) or type php\n", site.Name)
			continue
		}

		t.Logf("== BEGIN TestDdevImportFiles for %s\n", site.Name)
		runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

		testcommon.ClearDockerEnv()
		err := app.Init(site.Dir)
		assert.NoError(err)
		t.Cleanup(func() {
			err = os.Chdir(origDir)
			assert.NoError(err)
			err = app.Stop(true, false)
			assert.NoError(err)
		})
		err = os.Chdir(site.Dir)
		require.NoError(t, err)

		app.Hooks = map[string][]ddevapp.YAMLTask{"post-import-files": {{"exec-host": "touch hello-post-import-files-" + app.Name}}, "pre-import-files": {{"exec-host": "touch hello-pre-import-files-" + app.Name}}}

		err = app.Start()
		require.NoError(t, err)

		if site.FilesTarballURL != "" && app.GetUploadDir() != "" {
			_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
			assert.NoError(err)
			err = app.ImportFiles("", tarballPath, "")
			if err != nil {
				assert.NoError(err, "failed importing files tarball %s for site %s: %v", tarballPath, site.Name, err)
				continue
			}
		}

		if site.FilesZipballURL != "" {
			_, zipballPath, err := testcommon.GetCachedArchive(site.Name, "local-zipballs-files", "", site.FilesZipballURL)
			assert.NoError(err)
			err = app.ImportFiles("", zipballPath, "")
			if err != nil {
				assert.NoError(err)
				continue
			}
		}

		if site.FullSiteTarballURL != "" && site.FullSiteArchiveExtPath != "" {
			_, siteTarPath, err := testcommon.GetCachedArchive(site.Name, "local-site-tar", "", site.FullSiteTarballURL)
			if err != nil {
				assert.NoError(err)
				continue
			}
			err = app.ImportFiles("", siteTarPath, site.FullSiteArchiveExtPath)
			if err != nil {
				assert.NoError(err)
				continue
			}
		}

		if app.GetUploadDir() != "" {
			// Import trivial archive with various types of archive/compression and verify that files arrive
			extensions := []string{"tgz", "zip", "tar.xz", "tar.bz2", "tar.gz", "tar.zst"}
			for _, ext := range extensions {
				tarballPath := filepath.Join(origDir, "testdata", t.Name(), "files."+ext)
				_ = os.RemoveAll(filepath.Join(app.GetHostUploadDirFullPath(), "files."+ext+".txt"))

				err = app.ImportFiles("", tarballPath, "")
				if err != nil {
					assert.NoError(err)
					continue
				}
				assert.FileExists(filepath.Join(app.GetHostUploadDirFullPath(), ext+".txt"))

				// Make sure the imported file also appears inside the container
				stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
					Cmd: fmt.Sprintf("file %s", app.GetContainerUploadDir()),
				})
				require.NoError(t, err, "Expected file not found inside container, err='%v', stdout='%s', stderr='%s'", err, stdout, stderr)
			}
			assert.FileExists("hello-pre-import-files-" + app.Name)
			assert.FileExists("hello-post-import-files-" + app.Name)
			err = os.Remove("hello-pre-import-files-" + app.Name)
			assert.NoError(err)
			err = os.Remove("hello-post-import-files-" + app.Name)
			assert.NoError(err)
		}
		runTime()
	}
}

// TestDdevUploadDirNoPackage tests if the getUploadDir(s) returns what's expected for each app type.
func TestDdevUploadDirNoPackage(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	// Expected values for each (known) app type
	dirs := map[string][]string{
		nodeps.AppTypeWordPress:    {"wp-content/uploads"},
		nodeps.AppTypeCraftCms:     {"files"},
		nodeps.AppTypeDrupal6:      {"sites/default/files"},
		nodeps.AppTypeDrupal7:      {"sites/default/files"},
		nodeps.AppTypeDrupal11:     {"sites/default/files"},
		nodeps.AppTypeDrupal12:     {"sites/default/files"},
		nodeps.AppTypeJoomla:       {"images"},
		nodeps.AppTypeShopware6:    {"media"},
		nodeps.AppTypeBackdrop:     {"files"},
		nodeps.AppTypeTYPO3:        {"fileadmin"},
		nodeps.AppTypeMagento:      {"media"},
		nodeps.AppTypeMagento2:     {"media"},
		nodeps.AppTypeSilverstripe: {"assets"},
	}

	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}

		switchDir := site.Chdir()
		err := app.Init(site.Dir)
		assert.NoError(err)

		t.Logf("== BEGIN TestDdevUploadDir location for %s\n", site.Type)
		runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

		// Only check those that are not empty
		if dirs[site.Type] != nil {
			t.Logf("== Expected: %s\n", dirs[site.Type])
			t.Logf("== Actual: %s\n", app.GetUploadDirs())
			assert.EqualValues(dirs[site.Type], app.GetUploadDirs())
		}

		testcommon.ClearDockerEnv()

		runTime()
		switchDir()
	}
}

// TestDdevImportFilesCustomUploadDir ensures that files are imported to a custom upload directory when requested
func TestDdevImportFilesCustomUploadDir(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}

		switchDir := site.Chdir()
		t.Logf("== BEGIN TestDdevImportFilesCustomUploadDir for %s\n", site.Name)

		testcommon.ClearDockerEnv()
		err := app.Init(site.Dir)
		require.NoError(t, err)

		absUploadDir := filepath.Join(app.AppRoot, app.Docroot, app.GetUploadDir())
		err = os.MkdirAll(absUploadDir, 0755)
		assert.NoError(err)

		// Reset to use the default upload_dirs for the project
		err = app.Init(site.Dir)
		require.NoError(t, err)

		if site.FilesTarballURL != "" && site.UploadDirs != nil {
			// First, try import with the project-default upload_dirs
			// Make sure we don't have files to start
			fullTargetFilesPath := app.GetHostUploadDirFullPath()
			err = os.RemoveAll(fullTargetFilesPath)
			require.NoError(t, err)

			_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
			require.NoError(t, err)
			err = app.ImportFiles("", tarballPath, "")
			assert.NoError(err)

			// Ensure upload dir isn't empty
			dirEntrySlice, err := os.ReadDir(fullTargetFilesPath)
			assert.NoError(err)
			assert.NotEmpty(dirEntrySlice)

			// Second, try with a single custom upload_dirs
			targetFilesPath := "single/custom/target/dir"
			// This is automatically relative to docroot
			app.UploadDirs = []string{targetFilesPath}
			fullTargetFilesPath = app.GetHostUploadDirFullPath()
			err = os.MkdirAll(fullTargetFilesPath, 0755)
			require.NoError(t, err)
			err = fileutil.PurgeDirectory(fullTargetFilesPath)
			require.NoError(t, err)

			_, tarballPath, err = testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
			require.NoError(t, err)
			err = app.ImportFiles("", tarballPath, "")
			assert.NoError(err)
			dirEntrySlice, err = os.ReadDir(fullTargetFilesPath)
			assert.NoError(err)
			assert.NotEmpty(dirEntrySlice)

			// Now try explicit import to targeted import_dir
			secondTargetDir := "second/targeted/dir"
			secondTargetedFulPath := filepath.Join(app.AppRoot, app.Docroot, secondTargetDir)
			app.UploadDirs = []string{"sites/default/files", secondTargetDir}
			err = os.MkdirAll(secondTargetedFulPath, 0755)
			require.NoError(t, err)
			err = fileutil.PurgeDirectory(secondTargetedFulPath)
			require.NoError(t, err)
			_, tarballPath, err = testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
			require.NoError(t, err)
			err = app.ImportFiles(secondTargetDir, tarballPath, "")
			assert.NoError(err)
			dirEntrySlice, err = os.ReadDir(secondTargetedFulPath)
			assert.NoError(err)
			assert.NotEmpty(dirEntrySlice)

			// Try with a relative files dir, like ../private
			if app.Docroot != "" {
				targetFilesPath = "../private"
				// This is automatically relative to docroot
				app.UploadDirs = []string{targetFilesPath}
				fullTargetFilesPath = app.GetHostUploadDirFullPath()
				err = os.MkdirAll(fullTargetFilesPath, 0755)
				require.NoError(t, err)
				err = fileutil.PurgeDirectory(fullTargetFilesPath)
				require.NoError(t, err)

				_, tarballPath, err = testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
				require.NoError(t, err)
				err = app.ImportFiles("", tarballPath, "")
				assert.NoError(err)
				dirEntrySlice, err = os.ReadDir(fullTargetFilesPath)
				assert.NoError(err)
				assert.NotEmpty(dirEntrySlice)

				// Try with upload_dir that is outside project
				app.UploadDirs = []string{"../../nowhere"}
				_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
				require.NoError(t, err)
				err = app.ImportFiles("", tarballPath, "")
				assert.Error(err)
			}
		}

		if site.FilesZipballURL != "" {
			_, zipballPath, err := testcommon.GetCachedArchive(site.Name, "local-zipballs-files", "", site.FilesZipballURL)
			require.NoError(t, err)
			err = app.ImportFiles("", zipballPath, "")
			assert.NoError(err)

			// Ensure upload dir isn't empty
			dirEntrySlice, err := os.ReadDir(absUploadDir)
			assert.NoError(err)
			assert.NotEmpty(dirEntrySlice)
		}

		if site.FullSiteTarballURL != "" && site.FullSiteArchiveExtPath != "" {
			_, siteTarPath, err := testcommon.GetCachedArchive(site.Name, "local-site-tar", "", site.FullSiteTarballURL)
			require.NoError(t, err)
			err = app.ImportFiles("", siteTarPath, site.FullSiteArchiveExtPath)
			assert.NoError(err)

			// Ensure upload dir isn't empty
			dirEntrySlice, err := os.ReadDir(absUploadDir)
			assert.NoError(err)
			assert.NotEmpty(dirEntrySlice)
		}

		switchDir()
	}
}

// TestValidateUploadDirs verifies that an upload_dir escaping AppRoot is rejected,
// while one that climbs out of the docroot but stays within AppRoot remains valid.
func TestValidateUploadDirs(t *testing.T) {
	assert := asrt.New(t)

	testDir := testcommon.CreateTmpDir(t.Name())
	t.Cleanup(func() {
		_ = os.RemoveAll(testDir)
	})

	err := os.MkdirAll(filepath.Join(testDir, "web"), 0755)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(testDir, false)
	require.NoError(t, err)
	app.Docroot = "web"

	// A sibling of the docroot, still inside AppRoot, must remain valid.
	app.UploadDirs = []string{"../private"}
	assert.Equal([]string{"../private"}, app.GetUploadDirs())

	// Anything that resolves outside AppRoot must be rejected.
	app.UploadDirs = []string{"../../outside"}
	assert.Empty(app.GetUploadDirs())
}

// TestUploadDirs tests the functionality of multiple upload directories
// Requires a project where the docroot is in a subdirectory, as Drupal's 'web' directory.
// It checks the DDEV_FILES_DIRS and DDEV_FILES_DIR environment variables
func TestUploadDirs(t *testing.T) {
	if globalconfig.DdevGlobalConfig.NoBindMounts {
		t.Skip("Skipping TestUploadDirs because running with no_bind_mounts")
	}
	testDir := testcommon.CreateTmpDir(t.Name())

	origDir, _ := os.Getwd()
	_ = os.Chdir(testDir)

	app, err := ddevapp.NewApp(testDir, false)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.Chdir(origDir)
		_ = os.RemoveAll(testDir)
	})

	err = os.MkdirAll(filepath.Join(app.AppRoot, "web"), 0755)
	require.NoError(t, err)

	app.Docroot = "web"
	app.Name = t.Name()
	// Set up multiple upload directories for testing
	app.UploadDirs = []string{"uploads", "media", "assets", "some/other/dir", "../private"}
	app.PerformanceMode = types.PerformanceModeMutagen
	_ = app.Stop(true, false)
	err = app.WriteConfig()
	require.NoError(t, err, "Failed to write config")

	// Start the app to apply the configuration
	err = app.Start()
	require.NoError(t, err, "Failed to start app")

	out, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "echo ${DDEV_FILES_DIRS}",
	})
	require.NoError(t, err)
	envDirs := strings.Split(out, ",")

	out, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "echo ${DDEV_FILES_DIR}",
	})
	require.NoError(t, err)
	firstDir := strings.Trim(out, " \n\t")

	// Verify that each upload_dir is properly bind-mounted
	// when using mutagen.
	hostDocroot := app.GetAbsDocroot(false)
	containerDocroot := app.GetAbsDocroot(true)
	for i, dir := range app.UploadDirs {
		hostPath := filepath.Join(hostDocroot, dir)
		containerPath := path.Join(containerDocroot, dir)

		// Check DDEV_FILES_DIR
		if i == 0 {
			require.EqualValues(t, containerPath, firstDir)
		}

		// Check against the values in DDEV_FILES_DIRS
		require.EqualValues(t, containerPath, strings.Trim(envDirs[i], " \n\t"))

		// Check that the directory exists on the host
		require.True(t, fileutil.FileExists(hostPath), "Host directory %s does not exist", hostPath)

		// Check that the directory is bind-mounted in the container
		out, _, err := app.Exec(&ddevapp.ExecOpts{
			Service: "web",
			Cmd:     fmt.Sprintf("df -T %s | grep -v Mounted", containerPath),
		})
		require.NoError(t, err, "Error checking bind-mount for %s", containerPath)
		re := regexp.MustCompile(`\s+`)
		parts := re.Split(out, -1)
		require.Len(t, parts, 8)
		mountedOn := parts[6]
		require.EqualValues(t, containerPath, mountedOn)
	}
}

// TestDdevExec tests the execution of commands inside a Docker container of a site.
func TestDdevExec(t *testing.T) {
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}
	testDir, _ := os.Getwd()

	site := TestSites[0]
	switchDir := site.Chdir()
	runTime := util.TimeTrackC(fmt.Sprintf("%s DdevExec", site.Name))

	// Make a dummy service out of busybox
	err := fileutil.CopyFile(filepath.Join(testDir, "testdata", t.Name(), "docker-compose.busybox.yaml"), filepath.Join(site.Dir, ".ddev", "docker-compose.busybox.yaml"))
	assert.NoError(err)

	err = app.Init(site.Dir)
	assert.NoError(err)

	origWebEnvironment := app.WebEnvironment
	origGlobalWebEnvironment := globalconfig.DdevGlobalConfig.WebEnvironment
	t.Cleanup(func() {
		app.Hooks = nil
		app.WebEnvironment = origWebEnvironment
		globalconfig.DdevGlobalConfig.WebEnvironment = origGlobalWebEnvironment
		err = app.Stop(true, false)
		assert.NoError(err)
		err = app.WriteConfig()
		assert.NoError(err)
		_ = os.RemoveAll(filepath.Join(site.Dir, ".ddev", "docker-compose.busybox.yaml"))
		_ = os.RemoveAll(filepath.Join(site.Dir, ".ddev", ".env.web.ddevexectest"))
	})

	app.Hooks = map[string][]ddevapp.YAMLTask{"post-exec": {{"exec-host": "touch hello-post-exec-" + app.Name}}, "pre-exec": {{"exec-host": "touch hello-pre-exec-" + app.Name}}}
	app.WebEnvironment = append(app.WebEnvironment, "DDEV_TEST_EXEC_BARE", "DDEV_TEST_EXEC_OVERRIDE=project", "DDEV_TEST_EXEC_IN_ENV_FILE")
	globalconfig.DdevGlobalConfig.WebEnvironment = append(slices.Clone(origGlobalWebEnvironment), "DDEV_TEST_EXEC_GLOBAL_BARE", "DDEV_TEST_EXEC_OVERRIDE=global")
	err = os.WriteFile(filepath.Join(site.Dir, ".ddev", ".env.web.ddevexectest"), []byte("DDEV_TEST_EXEC_IN_ENV_FILE=file\n"), 0644)
	require.NoError(t, err)
	for _, name := range []string{"DDEV_TEST_EXEC_BARE", "DDEV_TEST_EXEC_GLOBAL_BARE", "DDEV_TEST_EXEC_IN_ENV_FILE", "AI_AGENT"} {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}

	startErr := app.Start()
	if startErr != nil {
		logs, health, err := ddevapp.GetErrLogsFromApp(app, startErr)
		assert.NoError(err)
		t.Fatalf("app.Start() failed err=%v, health:\n%s\n\nlogs from broken container:\n=======\n%s\n========\n", startErr, health, logs)
	}

	out, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "pwd",
	})
	assert.NoError(err)
	assert.Contains(out, "/var/www/html")

	err = app.MutagenSyncFlush()
	assert.NoError(err)

	assert.FileExists("hello-pre-exec-" + app.Name)
	assert.FileExists("hello-post-exec-" + app.Name)
	err = os.Remove("hello-pre-exec-" + app.Name)
	assert.NoError(err)
	err = os.Remove("hello-post-exec-" + app.Name)
	assert.NoError(err)

	out, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Dir:     "/usr/local",
		Cmd:     "pwd",
	})
	assert.NoError(err)
	assert.Contains(out, "/usr/local")

	// Variables set on the host after start, as an agent does, reach the
	// container on exec; a bare web_environment name reaches only web, and
	// loses to an env file there, as it did at start.
	t.Setenv("AI_AGENT", "ddev-test-agent")
	t.Setenv("DDEV_TEST_EXEC_BARE", "project-value")
	t.Setenv("DDEV_TEST_EXEC_GLOBAL_BARE", "global-value")
	t.Setenv("DDEV_TEST_EXEC_IN_ENV_FILE", "host-value")
	out, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: `echo "${AI_AGENT}:${DDEV_TEST_EXEC_BARE}:${DDEV_TEST_EXEC_GLOBAL_BARE}:${DDEV_TEST_EXEC_OVERRIDE}:${DDEV_TEST_EXEC_IN_ENV_FILE}"`,
	})
	require.NoError(t, err)
	require.Equal(t, "ddev-test-agent:project-value:global-value:project:file\n", out)
	out, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "busybox",
		Cmd:     `echo "${AI_AGENT}:${DDEV_TEST_EXEC_BARE:-}:${DDEV_TEST_EXEC_GLOBAL_BARE:-}"`,
	})
	require.NoError(t, err)
	require.Equal(t, "ddev-test-agent::\n", out)

	// Try out a execRaw example
	out, _, err = app.Exec(&ddevapp.ExecOpts{
		RawCmd: []string{"ls", "/usr/local"},
	})
	assert.NoError(err)
	assert.True(strings.HasPrefix(out, "bin\netc\n"))

	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s -e 'DROP DATABASE db;'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf(`%s information_schema -e 'CREATE DATABASE db;'`, app.GetDBClientCommand()),
	})
	assert.NoError(err)

	// Make sure that exec works on non-ddev container like busybox as well
	grepOpts := &ddevapp.ExecOpts{
		Service: "busybox",
		Cmd:     "ls | grep bin",
	}
	_, _, err = app.Exec(grepOpts)
	assert.NoError(err)

	_, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Service: "busybox",
		Cmd:     "echo $ENVDOESNOTEXIST",
	})
	assert.Error(err)
	assert.Contains(stderr, "parameter not set")

	errorOpts := &ddevapp.ExecOpts{
		Service: "busybox",
		Cmd:     "this is an error;",
	}
	_, stderr, err = app.Exec(errorOpts)
	assert.Error(err)
	assert.Contains(stderr, "this: not found")
	// The Tty/NoCapture interactive path (used by `ddev ssh`) should also surface errors.
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service:   "busybox",
		Cmd:       "this is an error;",
		Tty:       true,
		NoCapture: true,
	})
	assert.Error(err)

	// Now kill the busybox service and make sure that responses to app.Exec are correct
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		t.Fatalf("Could not get docker client: %v", err)
	}
	bbc, err := dockerutil.FindContainerByName(fmt.Sprintf("ddev-%s-%s", app.Name, "busybox"))
	require.NoError(t, err)
	require.NotEmpty(t, bbc)
	timeout := 2
	_, err = apiClient.ContainerStop(ctx, bbc.ID, client.ContainerStopOptions{Timeout: &timeout})
	assert.NoError(err)

	simpleOpts := ddevapp.ExecOpts{
		Service: "busybox",
		Cmd:     "ls",
	}
	stdout, stderr, err := app.Exec(&simpleOpts)
	require.Error(t, err, "stdout='%s', stderr='%s'", stdout, stderr)
	require.True(t, strings.Contains(err.Error(), "not currently running") || strings.Contains(err.Error(), "is not running") || strings.Contains(err.Error(), "state=exited"), "stdout='%s', stderr='%s'", stdout, stderr)

	_, err = apiClient.ContainerRemove(ctx, bbc.ID, client.ContainerRemoveOptions{Force: true})
	assert.NoError(err)
	_, _, err = app.Exec(&simpleOpts)
	assert.Error(err)
	assert.Contains(err.Error(), "does not exist")
	assert.Contains(err.Error(), "state=doesnotexist")

	// Test use of RawCmd, should see the single quotes in there
	stdout, stderr, err = app.Exec(&ddevapp.ExecOpts{
		RawCmd: []string{"bash", "-c", `echo '"hi there"'`},
	})
	assert.NoError(err)
	assert.Contains(stdout, `"hi there"`, "stdout=%s, stderr=%s", stdout, stderr)

	runTime()
	switchDir()
}

// TestDdevLogs tests the container log output functionality.
func TestDdevLogs(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	// Skip test because on Windows because the CaptureUserOut() hangs, at least
	// sometimes.
	if nodeps.IsWindows() {
		t.Skip("Skipping test TestDdevLogs on Windows")
	}

	app := &ddevapp.DdevApp{}

	site := TestSites[0]
	switchDir := site.Chdir()
	runTime := util.TimeTrackC(fmt.Sprintf("%s DdevLogs", site.Name))

	err := app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
	})

	startErr := app.StartAndWait(0)
	if startErr != nil {
		logs, health, err := ddevapp.GetErrLogsFromApp(app, startErr)
		assert.NoError(err)
		t.Fatalf("app.Start failed, err=%v, health=\n%s\n\nlogs=\n========\n%s\n===========\n", startErr, health, logs)
	}

	out, err := app.CaptureLogs("web", false, "")
	assert.NoError(err)
	assert.Contains(out, "Server started")

	out, err = app.CaptureLogs("db", false, "")
	assert.NoError(err)
	assert.Contains(out, "MySQL init process done. Ready for start up.")

	// Test that we can get logs when project is stopped also
	err = app.Pause()
	assert.NoError(err)

	out, err = app.CaptureLogs("web", false, "")
	assert.NoError(err)
	assert.Contains(out, "Server started")

	out, err = app.CaptureLogs("db", false, "")
	assert.NoError(err)
	assert.Contains(out, "MySQL init process done. Ready for start up.")

	runTime()
	switchDir()
}

// TestDdevDescribe tests that the describe command works properly on a running
// and also a stopped project.
func TestDdevDescribe(t *testing.T) {
	origDir, _ := os.Getwd()
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	site := TestSites[0]

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)

	// Copy testdata docker-compose file to test x-ddev.describe functionality
	testdataDir := filepath.Join(origDir, "testdata", "TestDdevDescribe")
	composeFile := filepath.Join(testdataDir, "docker-compose.testservice.yaml")
	destFile := filepath.Join(app.AppRoot, ".ddev", "docker-compose.testservice.yaml")
	err = fileutil.CopyFile(composeFile, destFile)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		app.Hooks = nil
		err = app.WriteConfig()
		assert.NoError(err)
		// Clean up the copied docker-compose file
		_ = os.Remove(destFile)
	})
	err = os.Chdir(site.Dir)
	require.NoError(t, err)
	app.Hooks = map[string][]ddevapp.YAMLTask{"post-describe": {{"exec-host": "touch ${DDEV_APPROOT}/hello-post-describe-" + app.Name}}, "pre-describe": {{"exec-host": "touch ${DDEV_APPROOT}/hello-pre-describe-" + app.Name}}}
	err = app.WriteConfig()
	require.NoError(t, err)

	// Test both stopped and running states
	for _, state := range []struct {
		name    string
		running bool
	}{
		{"stopped", false},
		{"running", true},
	} {
		t.Run(state.name, func(t *testing.T) {
			if state.running {
				startErr := app.StartAndWait(0)

				// If we have a problem starting, get the container logs and output.
				if startErr != nil {
					out, logsErr := app.CaptureLogs("web", false, "")
					assert.NoError(logsErr)

					healthcheck, inspectErr := exec.RunCommandPipe("sh", []string{"-c", fmt.Sprintf("docker inspect ddev-%s-web|jq -r '.[0].State.Health.Log[-1]'", app.Name)})
					assert.NoError(inspectErr)

					t.Fatalf("app.StartAndWait(%s) failed: %v, \nweb container healthcheck='%s', \n== web container logs=\n%s\n== END web container logs ==", site.Name, err, healthcheck, out)
				}
			} else {
				err = app.Stop(false, false)
				assert.NoError(err)
				// Ensure we have fresh compose config for stopped state
				_ = app.DockerEnv()
				err = app.WriteDockerComposeYAML()
				require.NoError(t, err)
			}

			desc, err := app.Describe(false)
			assert.NoError(err)
			if state.running {
				assert.EqualValues(ddevapp.SiteRunning, desc["status"], "")
			} else {
				assert.EqualValues(ddevapp.SiteStopped, desc["status"], "")
			}
			assert.EqualValues(app.GetName(), desc["name"])
			assert.EqualValues(fileutil.ShortHomeJoin(app.GetAppRoot()), desc["shortroot"])
			assert.EqualValues(app.GetAppRoot(), desc["approot"])
			assert.EqualValues(app.GetPhpVersion(), desc["php_version"])

			// Verify x-ddev.describe functionality
			services, ok := desc["services"].(map[string]map[string]any)
			require.True(t, ok, "services should be a map[string]map[string]interface{}")
			testservice, ok := services["testservice"]
			require.True(t, ok, "testservice should exist in services")
			describeValue, ok := testservice["describe-url-port"].(string)
			require.True(t, ok, "describe-url-port field should exist in testservice")
			assert.Equal("url-port Test service description for testservice", describeValue, "describe-url-port value should match x-ddev.describe from docker-compose file")
			describeValue, ok = testservice["describe-info"].(string)
			require.True(t, ok, "describe-info field should exist in testservice")
			assert.Equal("info test info for testservice", describeValue, "info Test service description for busybox2")

			assert.FileExists("hello-pre-describe-" + app.Name)
			assert.FileExists("hello-post-describe-" + app.Name)
			err = os.Remove("hello-pre-describe-" + app.Name)
			assert.NoError(err)
			err = os.Remove("hello-post-describe-" + app.Name)
			assert.NoError(err)
		})
	}
}

// TestCleanupWithoutCompose ensures app containers can be properly cleaned up without a docker-compose config file present.
func TestCleanupWithoutCompose(t *testing.T) {
	assert := asrt.New(t)

	// Skip test because we can't rename folders while they're in use if running on Windows or with Mutagen.
	if nodeps.IsWindows() || nodeps.PerformanceModeDefault == types.PerformanceModeMutagen {
		t.Skip("Skipping test TestCleanupWithoutCompose; doesn't work on Windows or Mutagen because of renaming of whole project directory")
	}

	origDir, _ := os.Getwd()
	site := TestSites[0]

	app := &ddevapp.DdevApp{}

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)

	// Ensure we have a site started so we have something to cleanup

	err = app.Start()
	require.NoError(t, err)

	// Setup by creating temp directory and nesting a folder for our site.
	tempPath := testcommon.CreateTmpDir("site-copy")
	siteCopyDest := filepath.Join(tempPath, "site")

	// Move site directory to a temp directory to mimic a missing directory.
	err = os.Rename(site.Dir, siteCopyDest)
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		// Move the site directory back to its original location.
		err = os.Rename(siteCopyDest, site.Dir)
		assert.NoError(err)
		_ = os.RemoveAll(tempPath)
	})

	// Call the Stop command()
	// Notice that we set the removeData parameter to true.
	// This gives us added test coverage over sites with missing directories
	// by ensuring any associated database files get cleaned up as well.
	err = app.Stop(true, false)
	assert.NoError(err)
	assert.Empty(globalconfig.DdevProjectList[app.Name])
	for _, containerType := range []string{"web", "db"} {
		_, err := constructContainerName(containerType, app)
		assert.Error(err)
	}

	// Ensure there are no volumes associated with this project
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		t.Fatalf("Could not get docker client: %v", err)
	}
	volumes, err := apiClient.VolumeList(ctx, client.VolumeListOptions{})
	assert.NoError(err)
	for _, vol := range volumes.Items {
		assert.False(vol.Labels["com.docker.compose.project"] == "ddev"+strings.ToLower(app.GetName()))
	}
}

// TestGetAppsEmpty ensures that GetActiveProjects returns an empty list when no applications are running.
func TestGetAppsEmpty(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	assert := asrt.New(t)

	// Ensure test sites are removed
	for _, site := range TestSites {
		if site.Disable {
			continue
		}

		app := &ddevapp.DdevApp{}

		switchDir := site.Chdir()

		testcommon.ClearDockerEnv()
		err := app.Init(site.Dir)
		assert.NoError(err)

		status, _ := app.SiteStatus()
		if status != ddevapp.SiteStopped {
			err = app.Stop(true, false)
			assert.NoError(err)
		}
		switchDir()
	}

	apps := ddevapp.GetActiveProjects()
	assert.Equal(0, len(apps), "Expected to find no apps but found %d apps=%v", len(apps), apps)
}

type URLRedirectExpectations struct {
	url                 string
	uri                 string
	expectedRedirectURI string
	expectStatus        int
}

// TestAppdirAlreadyInUse tests trying to start a project in an already-used
// directory will fail
func TestAppdirAlreadyInUse(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)
	originalProjectName := t.Name() + "-originalproject"
	secondProjectName := t.Name() + "_secondproject"
	origDir, _ := os.Getwd()
	// Create a temporary directory and switch to it.
	testDir := testcommon.CreateTmpDir(t.Name())

	app, err := ddevapp.NewApp(testDir, false)

	t.Cleanup(func() {
		app.Name = originalProjectName
		_ = app.Stop(true, false)
		app.Name = secondProjectName
		_ = app.Stop(true, false)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	// Write/create global with the name "originalproject"
	app.Name = originalProjectName
	require.NoError(t, err)
	err = app.WriteConfig()
	require.NoError(t, err)
	err = app.Start()
	require.NoError(t, err)

	// Now change the project name and look for the complaint
	app.Name = secondProjectName

	err = app.Start()
	assert.Error(err)
	assert.Contains(err.Error(), "already contains a project named '"+originalProjectName)
	err = app.Stop(true, false)
	assert.NoError(err)

	// Change back to original name
	app.Name = originalProjectName
	assert.NoError(err)

	err = app.Start()
	assert.NoError(err)

	// Now stop and make sure the behavior is same with everything stopped
	err = app.Stop(false, false)
	assert.NoError(err)

	// Now change the project name again and look for the error
	app.Name = secondProjectName
	err = app.Start()
	assert.Error(err)
	assert.Contains(err.Error(), "already contains a project named '"+originalProjectName)
}

// TestHttpsRedirection tests to make sure that webserver and php redirect to correct
// scheme (http or https).
func TestHttpsRedirection(t *testing.T) {
	if nodeps.IsAppleSilicon() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	if globalconfig.GetCAROOT() == "" {
		t.Skip("Skipping because MkcertCARoot is not set, no https")
	}
	testcommon.SkipUnlessDefaultEnvironment(t)

	assert := asrt.New(t)
	testcommon.ClearDockerEnv()
	packageDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	appDir := filepath.Join(testDir, t.Name())
	err := fileutil.CopyDir(filepath.Join(packageDir, "testdata", t.Name()), appDir)
	require.NoError(t, err)
	err = os.Chdir(appDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(appDir, true)
	require.NoError(t, err)

	_ = app.Stop(true, false)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(packageDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	// redir_*.php use a 302; the /subdir trailing-slash redirect is a 301.
	expectations := []URLRedirectExpectations{
		{app.GetHTTPSURL(), "/redir_relative.php", "/landed.php", http.StatusFound},
		{app.GetHTTPURL(), "/redir_relative.php", "/landed.php", http.StatusFound},
	}

	// The simple redirect logic in `landed.php` and /subdir can only handle default ports 80 and 443
	if app.GetPrimaryRouterHTTPSPort() == "443" && app.GetPrimaryRouterHTTPPort() == "80" {
		expectations = append(expectations, URLRedirectExpectations{app.GetHTTPSURL(), "/redir_abs.php", "/landed.php", http.StatusFound})
		expectations = append(expectations, URLRedirectExpectations{app.GetHTTPURL(), "/redir_abs.php", "/landed.php", http.StatusFound})
		expectations = append(expectations, URLRedirectExpectations{app.GetHTTPSURL(), "/subdir", "/subdir/", http.StatusMovedPermanently})
		expectations = append(expectations, URLRedirectExpectations{app.GetHTTPURL(), "/subdir", "/subdir/", http.StatusMovedPermanently})
	}

	projectTypes := ddevapp.GetValidAppTypes()
	webserverTypes := []string{nodeps.WebserverNginxFPM, nodeps.WebserverApacheFPM}
	if testcommon.IsGotestShort(t) {
		projectTypes = []string{nodeps.AppTypePHP, nodeps.AppTypeDrupal12}
	}
	for _, projectType := range projectTypes {
		// TODO: Fix the Laravel config so it can do the redir_abs.php successfully on nginx-fpm
		if projectType == nodeps.AppTypeLaravel {
			t.Log("Skipping Laravel because it can't pass absolute redirect test, fix config")
			continue
		}
		for _, webserverType := range webserverTypes {
			app.WebserverType = webserverType
			app.Type = projectType
			err = app.WriteConfig()
			assert.NoError(err)

			// Do a start on the configured site.
			app, err = ddevapp.GetActiveApp("")
			require.NoError(t, err)
			err = app.StartAndWait(5)
			if err != nil {
				t.Logf("app.Start() failed with projectType=%s, webserverType=%s, err=%v", projectType, webserverType, err)
				appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, err)
				assert.NoError(getLogsErr)
				require.NoError(t, err, "app.StartAndWait failure; err=%v \nhealthchecks:\n%s\n\n===== container logs ==\n%s\n", err, health, appLogs)
			}
			// Test for directory redirects under https and http
			for _, parts := range expectations {
				reqURL := parts.url + parts.uri
				// t.Logf("TestHttpsRedirection trying URL %s with webserver_type=%s", reqURL, webserverType)
				// Add extra hit to avoid occasional nil result
				out, resp, err := testcommon.GetLocalHTTPResponse(t, reqURL,
					testcommon.WithExpectStatus(parts.expectStatus),
					testcommon.WithMaxAttempts(2),
				)

				require.NotNil(t, resp, "resp was nil for projectType=%s webserver_type=%s url=%s, err=%v, out='%s'", projectType, webserverType, reqURL, err, out)
				if resp != nil {
					locHeader := resp.Header.Get("Location")

					expectedRedirect := parts.expectedRedirectURI
					// However, if we're hitting redir_abs.php (or apache hitting directory), the redirect will be the whole url.
					if strings.Contains(parts.uri, "redir_abs.php") || webserverType != nodeps.WebserverNginxFPM {
						expectedRedirect = parts.url + parts.expectedRedirectURI
					}
					// Except the php relative redirect is always relative.
					if strings.Contains(parts.uri, "redir_relative.php") {
						expectedRedirect = parts.expectedRedirectURI
					}
					assert.EqualValues(expectedRedirect, locHeader, "For project type=%s webserver_type=%s url='%s' expected redirect '%s' != actual '%s'", projectType, webserverType, reqURL, expectedRedirect, locHeader)
				}
			}
		}
	}
}

// TestGetAllURLs ensures the GetAllURLs function returns the expected number of URLs,
// and include the direct web container URLs.
func TestGetAllURLs(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	site := TestSites[0]
	runTime := util.TimeTrackC(fmt.Sprintf("%s GetAllURLs", site.Name))

	testcommon.ClearDockerEnv()
	app := new(ddevapp.DdevApp)

	err := app.Init(site.Dir)
	assert.NoError(err)

	// Add some additional hostnames
	app.AdditionalHostnames = []string{"sub1", "sub2", "sub3"}

	err = app.WriteConfig()
	assert.NoError(err)

	err = app.StartAndWait(0)
	require.NoError(t, err)

	_, _, urls := app.GetAllURLs()

	// Convert URLs to map[string]bool
	urlMap := make(map[string]bool)
	for _, u := range urls {
		urlMap[u] = true
	}

	if app.CanUseHTTPOnly() {
		t.Logf("Warning: app.CanUseHTTPOnly=%v", app.CanUseHTTPOnly())
	}
	// We expect one or two URLs for each hostname (http/https) and one or two direct web container address.
	baseURLExpectation := len(app.GetHostnames())
	if !app.CanUseHTTPOnly() {
		baseURLExpectation = baseURLExpectation*2 + 2
	} else {
		baseURLExpectation = baseURLExpectation + 1
	}
	assert.Equal(baseURLExpectation, len(urlMap), "Unexpected number of URLs returned: %d. CanUseHTTPOnly=%v Actual URLs are %v. urls=%v app.GetHostnames()=%v", len(urlMap), app.CanUseHTTPOnly(), urlMap, urls, app.GetHostnames())

	// Ensure urlMap contains direct address of the web container
	webContainer, err := app.FindContainerByType("web")
	assert.NoError(err)
	require.NotEmpty(t, webContainer)

	expectedDirectAddress := app.GetWebContainerDirectHTTPSURL()
	if globalconfig.GetCAROOT() == "" {
		expectedDirectAddress = app.GetWebContainerDirectHTTPURL()
	}

	exists := urlMap[expectedDirectAddress]

	assert.True(exists, "URL list for app: %s does not contain direct web container address: %s", app.Name, expectedDirectAddress)

	// Multiple projects can't run at the same time with the fqdns, so we need to clean
	// up these for tests that run later.
	app.AdditionalFQDNs = []string{}
	app.AdditionalHostnames = []string{}
	err = app.WriteConfig()
	assert.NoError(err)

	err = app.Stop(true, false)
	assert.NoError(err)

	runTime()
}

// TestGetWebContainerDirectURLs tests the GetWebContainerDirectHTTPURL and GetWebContainerDirectHTTPSURL functions
func TestGetWebContainerDirectURLs(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	// Make sure this leaves us in the original test directory
	testDir, _ := os.Getwd()
	//nolint: errcheck
	defer os.Chdir(testDir)

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	runTime := util.TimeTrackC(fmt.Sprintf("%s TestGetWebContainerDirectURLs", site.Name))
	defer runTime()

	err := app.Init(site.Dir)
	assert.NoError(err)

	// Start the app to ensure we have a running container
	err = app.Start()
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
	})

	// Verify that GetWebContainerDirectHTTPURL returns a valid URL
	httpURL := app.GetWebContainerDirectHTTPURL()
	assert.NotEmpty(httpURL, "GetWebContainerDirectHTTPURL should return a non-empty URL")
	assert.Contains(httpURL, "http://", "HTTP URL should start with http://")

	// Verify that GetWebContainerDirectHTTPSURL returns a valid URL
	httpsURL := app.GetWebContainerDirectHTTPSURL()
	assert.NotEmpty(httpsURL, "GetWebContainerDirectHTTPSURL should return a non-empty URL")
	assert.Contains(httpsURL, "https://", "HTTPS URL should start with https://")

	// Verify that the URLs contain the Docker IP
	dockerIP, err := dockerutil.GetDockerIP()
	assert.NoError(err, "GetDockerIP should not return an error")
	assert.Contains(httpURL, dockerIP, "HTTP URL should contain the Docker IP")
	assert.Contains(httpsURL, dockerIP, "HTTPS URL should contain the Docker IP")

	// Verify that the URLs contain the correct ports
	httpPort, err := app.GetPublishedPortForPrivatePort("web", 80)
	assert.NoError(err, "GetPublishedPortForPrivatePort should not return an error for HTTP port")
	assert.Contains(httpURL, strconv.Itoa(httpPort), "HTTP URL should contain the correct port")

	httpsPort, err := app.GetPublishedPortForPrivatePort("web", 443)
	assert.NoError(err, "GetPublishedPortForPrivatePort should not return an error for HTTPS port")
	assert.Contains(httpsURL, strconv.Itoa(httpsPort), "HTTPS URL should contain the correct port")
}

// TestGetWebContainerDirectURLsErrorHandling tests error handling in GetWebContainerDirectHTTPURL and GetWebContainerDirectHTTPSURL
func TestGetWebContainerDirectURLsErrorHandling(t *testing.T) {
	assert := asrt.New(t)

	// Create a temporary directory for a new app
	testDir := testcommon.CreateTmpDir(t.Name())
	defer testcommon.CleanupDir(testDir)
	defer testcommon.Chdir(testDir)()

	// Create a new app that hasn't been started yet
	app, err := ddevapp.NewApp(testDir, true)
	require.NoError(t, err)

	// Verify that GetWebContainerDirectHTTPURL returns an empty string when container doesn't exist
	httpURL := app.GetWebContainerDirectHTTPURL()
	assert.Empty(httpURL, "GetWebContainerDirectHTTPURL should return an empty string when container doesn't exist")

	// Verify that GetWebContainerDirectHTTPSURL returns an empty string when container doesn't exist
	httpsURL := app.GetWebContainerDirectHTTPSURL()
	assert.Empty(httpsURL, "GetWebContainerDirectHTTPSURL should return an empty string when container doesn't exist")
}

// TestGetWebContainerDirectURLsWithGenericWebserver checks that every URL DDEV reports for a
// generic webserver project with web_extra_exposed_ports serves the project
func TestGetWebContainerDirectURLsWithGenericWebserver(t *testing.T) {
	t.Run("default router ports", func(t *testing.T) {
		if dockerutil.IsPodmanRootlessmacOS() || dockerutil.IsAppleContainer() {
			t.Skip("Skipping: podman rootless on macOS and Apple Container cannot bind privileged ports 80/443")
		}
		// The name from t.Name() would make ddev-<name>-web too long a DNS label for the router
		testGenericWebserverDirectURLs(t, "generic-direct-urls", 80, 443, false)
	})
	// Another provider's VM, or anything else, can hold the router ports, so
	// DDEV substitutes them on start. A test can't bind 80/443 without root on
	// Linux, so hold high ports instead.
	t.Run("busy router ports", func(t *testing.T) {
		testGenericWebserverDirectURLs(t, "generic-direct-busy", 29080, 29443, true)
	})
}

func testGenericWebserverDirectURLs(t *testing.T, name string, httpPort int, httpsPort int, occupyPorts bool) {
	assert := asrt.New(t)

	testDir := testcommon.CreateTmpDir(name)
	defer testcommon.CleanupDir(testDir)
	defer testcommon.Chdir(testDir)()

	dockerIP, err := dockerutil.GetDockerIP()
	require.NoError(t, err)
	if occupyPorts {
		ddevapp.RouterSubstitutePortsAssigned = make(map[int]bool)
		for _, p := range []int{httpPort, httpsPort} {
			listener, err := net.Listen("tcp", net.JoinHostPort(dockerIP, strconv.Itoa(p)))
			require.NoError(t, err)
			t.Cleanup(func() {
				_ = listener.Close()
			})
		}
		// Recreate the router on the configured ports for the tests that follow
		t.Cleanup(func() {
			_ = dockerutil.RemoveContainer(nodeps.RouterContainer)
		})
	}

	app, err := ddevapp.NewApp(testDir, true)
	require.NoError(t, err)
	app.Name = name
	app.WebserverType = nodeps.WebserverGeneric
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "svelte", WebContainerPort: 3000, HTTPPort: httpPort, HTTPSPort: httpsPort},
	}
	app.WebExtraDaemons = []ddevapp.WebExtraDaemon{
		{Name: "php-server", Command: "php -S 0.0.0.0:3000", Directory: "/var/www/html"},
	}
	err = os.WriteFile(filepath.Join(testDir, "testfile.html"), []byte("generic webserver test content"), 0644)
	require.NoError(t, err)
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
	})
	err = app.Start()
	require.NoError(t, err)

	httpPortErr := func(a *ddevapp.DdevApp) error {
		_, err := a.GetWebContainerDirectHTTPPort()
		return err
	}
	require.NoError(t, httpPortErr(app), "a generic webserver should have a direct HTTP port through its web_extra_exposed_ports, after start")
	httpURL := app.GetWebContainerDirectHTTPURL()

	// A fresh copy reads the ports the way `ddev describe` does
	app, err = ddevapp.NewApp(app.GetAppRoot(), true)
	require.NoError(t, err)
	if occupyPorts {
		require.NotEqual(t, strconv.Itoa(httpPort), app.GetPrimaryRouterHTTPPort(), "the router should use a substitute for a busy HTTP port")
	}
	require.NoError(t, httpPortErr(app), "a generic webserver should have a direct HTTP port through its web_extra_exposed_ports, in a fresh copy")
	require.Equal(t, httpURL, app.GetWebContainerDirectHTTPURL())
	require.Contains(t, httpURL, dockerIP)

	httpURLs, _, urls := app.GetAllURLs()
	if globalconfig.GetCAROOT() == "" {
		urls = httpURLs
	}
	require.Contains(t, urls, httpURL)
	t.Logf("Testing these URLs: %v", urls)
	const want = "generic webserver test content"
	for _, u := range urls {
		body, _, err := testcommon.GetLocalHTTPResponse(t, u+"/testfile.html")
		if err == nil && strings.Contains(body, want) {
			continue
		}
		recovered := logRouterDiagnostics(t, app.Name, u+"/testfile.html", want)
		// Docker Desktop can forward a router port to a stale target for a while
		// after the router is reconnected to update its aliases.
		if recovered && dockerutil.IsDockerDesktop() {
			t.Logf("%s failed at first (err=%v) and recovered; a known Docker Desktop port-forwarding delay", u, err)
			continue
		}
		t.Errorf("every reported URL should serve the project: %s err=%v body=%.200s", u, err, body)
	}
}

// logRouterDiagnostics records what the router had loaded when a URL check
// failed, whether the router serves the URL to a container on ddev_default,
// and how long the URL takes to recover from the host, to tell a route Traefik
// has not loaded yet from a connection dropped by the Docker provider's port
// forwarding. It returns whether the URL recovered.
func logRouterDiagnostics(t *testing.T, projectName string, rawURL string, want string) bool {
	t.Helper()
	router, err := ddevapp.FindDdevRouter()
	if err != nil || router == nil {
		t.Logf("router diagnostics: no router found: %v", err)
		return false
	}
	routes, stderr, err := dockerutil.Exec(router.ID, fmt.Sprintf(`curl -s "http://127.0.0.1:${TRAEFIK_MONITOR_PORT}/api/http/routers?search=%s"`, projectName), "0")
	t.Logf("router diagnostics: Traefik routers matching %s (err=%v, stderr=%s):\n%s", projectName, err, stderr, routes)
	t.Logf("router diagnostics: router config errors:\n%s", ddevapp.GetRouterConfigErrors())
	logs, err := exec.RunHostCommand("docker", "logs", "--tail", "40", router.ID)
	t.Logf("router diagnostics: last router log lines (err=%v):\n%s", err, logs)
	ports, err := exec.RunHostCommand("docker", "port", router.ID)
	t.Logf("router diagnostics: router published ports (err=%v):\n%s", err, ports)
	netModes := []string{dockerutil.NetName, "host"}
	// On ddev_default, a loopback URL points at the curl container itself.
	if parsed, err := url.Parse(rawURL); err == nil && (parsed.Hostname() == "localhost" || net.ParseIP(parsed.Hostname()).IsLoopback()) {
		netModes = []string{"host"}
	}
	for _, netMode := range netModes {
		out, err := exec.RunHostCommand("docker", "run", "--rm", "--network", netMode, ddevImages.GetWebImage(),
			"curl", "-sSk", "-o", "/dev/null", "-w", "%{http_code}", "--max-time", "5", rawURL)
		t.Logf("router diagnostics: curl %s from a container on network %s: %s (err=%v)", rawURL, netMode, out, err)
	}

	start := time.Now()
	for time.Since(start) < 60*time.Second {
		time.Sleep(2 * time.Second)
		body, _, err := testcommon.GetLocalHTTPResponse(t, rawURL)
		if err == nil && strings.Contains(body, want) {
			t.Logf("router diagnostics: %s recovered after %.0fs", rawURL, time.Since(start).Seconds())
			return true
		}
		t.Logf("router diagnostics: %s still failing after %.0fs: err=%v body=%.200s", rawURL, time.Since(start).Seconds(), err, body)
	}
	return false
}

// TestGetWebContainerDirectURLsWithDockerIPError tests behavior when GetDockerIP returns an error
func TestGetWebContainerDirectURLsWithDockerIPError(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	// Make sure this leaves us in the original test directory
	testDir, _ := os.Getwd()
	//nolint: errcheck
	defer os.Chdir(testDir)

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	err := app.Init(site.Dir)
	assert.NoError(err)

	// Start the app to ensure we have a running container
	err = app.Start()
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
	})

	// Save original DockerHost to restore it later
	_, origDockerHost, err := dockerutil.GetDockerContextNameAndHost()
	require.NoError(t, err)
	t.Cleanup(func() {
		err = dockerutil.ResetDockerHost(origDockerHost)
		require.NoError(t, err)
	})

	// Set an invalid DockerHost to force GetDockerIP to return an error
	err = dockerutil.ResetDockerHost("unix:///nonexistent/docker.sock")
	require.NoError(t, err)

	// Even with an invalid DockerHost, the functions should still work
	// because they handle the error internally by using the default IP (127.0.0.1)
	httpURL := app.GetWebContainerDirectHTTPURL()
	httpsURL := app.GetWebContainerDirectHTTPSURL()

	// The URLs should still be generated with the default Docker IP (127.0.0.1)
	// A warning will be logged but the functions should still return valid URLs
	_, err = app.GetPublishedPortForPrivatePort("web", 80)
	assert.NoError(err, "GetPublishedPortForPrivatePort should not return an error for HTTP port")

	// Verify that the URLs contain the default Docker IP (127.0.0.1)
	assert.Contains(httpURL, "http://127.0.0.1:", "GetWebContainerDirectHTTPURL should return a URL with the default Docker IP (127.0.0.1)")
	assert.Contains(httpsURL, "https://127.0.0.1:", "GetWebContainerDirectHTTPSURL should return a URL with the default Docker IP (127.0.0.1)")

	// Verify that the URLs contain valid ports
	assert.NotContains(httpURL, ":0", "HTTP URL should not contain port 0")
	assert.NotContains(httpsURL, ":0", "HTTPS URL should not contain port 0")
}

// TestPHPWebserverType checks usage of
// - webserver_type
// - nginx_full/nginx-site.conf version installed
// - Actual headers from site when nginx/apache installed per TestSite
func TestPHPWebserverType(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)

	for i, site := range TestSites {
		if site.Disable {
			t.Logf("Skipping TestSite %s=%d because disabled", site.Name, i)
			continue
		}
		runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

		app := new(ddevapp.DdevApp)

		err := app.Init(site.Dir)
		assert.NoError(err)
		if app.GetWebserverType() == nodeps.WebserverGeneric || app.GetType() == nodeps.AppTypeGeneric {
			t.Logf("Skipping TestSite %s=%d because generic webserver or generic type", site.Name, i)
			continue
		}

		t.Cleanup(func() {
			err = app.Stop(true, false)
			assert.NoError(err)
		})

		// Copy our phpinfo into the docroot of testsite.
		pwd, err := os.Getwd()
		assert.NoError(err)
		err = fileutil.CopyFile(filepath.Join(pwd, "testdata", t.Name(), "servertype.php"), filepath.Join(app.AppRoot, app.Docroot, "servertype.php"))

		assert.NoError(err)
		for _, app.WebserverType = range []string{nodeps.WebserverApacheFPM, nodeps.WebserverNginxFPM} {
			err = app.WriteConfig()
			assert.NoError(err)

			testcommon.ClearDockerEnv()

			startErr := app.Start()
			t.Cleanup(func() {
				err = app.Stop(true, false)
				assert.NoError(err)
			})
			if startErr != nil {
				appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, startErr)
				assert.NoError(getLogsErr)
				t.Fatalf("app.StartAndWait failure for WebserverType=%s; site.Name=%s; err=%v, health:\n%s\n\nlogs:\n=====\n%s\n=====\n", app.WebserverType, site.Name, startErr, health, appLogs)
			}
			out, resp, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/servertype.php")
			require.NoError(t, err)

			expectedServerType := "Apache/2"
			if app.WebserverType == nodeps.WebserverNginxFPM {
				expectedServerType = "nginx"
			}
			require.NotEmpty(t, resp.Header["Server"])
			require.NotEmpty(t, resp.Header["Server"][0])
			assert.Contains(resp.Header["Server"][0], expectedServerType, "Server header for project=%s, app.WebserverType=%s should be %s", app.Name, app.WebserverType, expectedServerType)
			require.Contains(t, out, expectedServerType, "For app.WebserverType=%s phpinfo expected servertype.php to show %s", app.WebserverType, expectedServerType)

			// Inspect first line of .ddev/nginx_full/nginx-site.conf to make sure we
			// have the right nginx config
			nginxConfigFile, err := os.Open(app.GetConfigPath("nginx_full/nginx-site.conf"))
			require.NoError(t, err)
			defer nginxConfigFile.Close()
			scanner := bufio.NewScanner(nginxConfigFile)
			// Read the first line
			if scanner.Scan() {
				firstLine := scanner.Text()
				// First line is like "# ddev drupal11 config"
				parts := strings.Split(firstLine, " ")
				require.Greater(t, len(parts), 3)
				require.Equal(t, app.Type, parts[2])
			}
			err = scanner.Err()
			require.NoError(t, err)

			err = app.Stop(true, false)
			require.NoError(t, err)
		}

		// Set the apptype back to whatever the default was so we don't break any following tests.
		testVar := os.Getenv("DDEV_TEST_WEBSERVER_TYPE")
		if testVar != "" {
			app.WebserverType = testVar
			err = app.WriteConfig()
			assert.NoError(err)
		}
		runTime()
	}
}

// TestWebserverMissingIndexExplanation checks that a docroot with no
// index.php/index.html gets ddev-webserver's own explanations on both
// nginx-fpm and apache-fpm (see 403.conf and 404.conf under
// containers/ddev-webserver): an explanatory 404 with the X-Ddev-404-Source
// header for a nonexistent file or .php file, an explanatory 403 with the
// X-Ddev-403-Source header for the docroot itself, and a directory listing
// wherever the project asked for one. An empty docroot is used rather than a
// TestSite, whose front controller would answer with the app's own 404.
// A nonexistent .php file is checked too: both webservers test the resolved
// script with `-f` and reject it before php-fpm, so ddev-webserver's
// explanation is shown instead of php-fpm's "No input file specified".
func TestWebserverMissingIndexExplanation(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)
	packageDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	appDir := filepath.Join(testDir, t.Name())
	err := os.MkdirAll(appDir, 0755)
	require.NoError(t, err)
	err = os.Chdir(appDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(appDir, true)
	require.NoError(t, err)
	app.Type = nodeps.AppTypePHP

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(packageDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	// A second directory with no index file, which the project turns listing on
	// for in the way each webserver expects.
	listingDir := filepath.Join(appDir, "listing")
	err = os.MkdirAll(listingDir, 0755)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(listingDir, "listed-file.txt"), []byte("listed"), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(listingDir, ".htaccess"), []byte("Options +Indexes\n"), 0644)
	require.NoError(t, err)
	nginxConfigDir := filepath.Join(appDir, ".ddev", "nginx")
	err = os.MkdirAll(nginxConfigDir, 0755)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(nginxConfigDir, "listing.conf"), []byte("location /listing/ {\n    autoindex on;\n}\n"), 0644)
	require.NoError(t, err)

	for _, webserverType := range []string{nodeps.WebserverNginxFPM, nodeps.WebserverApacheFPM} {
		app.WebserverType = webserverType
		err = app.WriteConfig()
		require.NoError(t, err)

		testcommon.ClearDockerEnv()
		startErr := app.Start()
		if startErr != nil {
			appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, startErr)
			assert.NoError(getLogsErr)
			t.Fatalf("app.Start() failure for WebserverType=%s: err=%v, health:\n%s\n\nlogs:\n=====\n%s\n=====\n", webserverType, startErr, health, appLogs)
		}

		out, resp, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/this-does-not-exist.html", testcommon.WithExpectStatus(http.StatusNotFound))
		require.NoError(t, err)
		require.Contains(t, out, "ddev-webserver", "for WebserverType=%s expected ddev-webserver's own 404 explanation with no docroot index file present", webserverType)
		require.NotEmpty(t, resp.Header.Get("X-Ddev-404-Source"), "for WebserverType=%s expected X-Ddev-404-Source header on a webserver-generated 404", webserverType)

		phpOut, phpResp, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/this-does-not-exist.php", testcommon.WithExpectStatus(http.StatusNotFound))
		require.NoError(t, err)
		require.Contains(t, phpOut, "ddev-webserver", "for WebserverType=%s expected ddev-webserver's own 404 explanation for a nonexistent .php file", webserverType)
		require.NotEmpty(t, phpResp.Header.Get("X-Ddev-404-Source"), "for WebserverType=%s expected X-Ddev-404-Source header on a webserver-generated 404", webserverType)

		// The docroot exists but has no index file, so it must produce the 403.
		out403, resp403, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/", testcommon.WithExpectStatus(http.StatusForbidden))
		require.NoError(t, err)
		require.Contains(t, out403, "ddev-webserver", "for WebserverType=%s expected ddev-webserver's own 403 explanation for a docroot with no index file", webserverType)
		require.NotEmpty(t, resp403.Header.Get("X-Ddev-403-Source"), "for WebserverType=%s expected X-Ddev-403-Source header on a webserver-generated 403", webserverType)

		// The explanation must not stand in for the missing index file, or the
		// listing the project asked for could never happen.
		testcommon.RequireLocalHTTPContent(t, app.GetWebContainerDirectHTTPURL()+"/listing/", "listed-file.txt")

		err = app.Stop(true, false)
		require.NoError(t, err)
	}
}

// TestWebserverAppLevel404PassesThrough checks that a 404 the application
// itself returns, with a body, reaches the client unchanged on nginx-fpm.
//
// nginx only intercepts a FastCGI error when an error_page exists for that
// status, so the `error_page 404` in common.d/404.conf (see
// TestWebserverMissingIndexExplanation) turned the `fastcgi_intercept_errors
// on` that the magento, magento2 and maho templates carried from a no-op into
// a rule that replaced every app-level 404 by ddev-webserver's own
// explanation. Those three types are checked, with php as the control whose
// template has always said off. The directive is nginx-only, so apache-fpm is
// not exercised here.
func TestWebserverAppLevel404PassesThrough(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)
	packageDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	appDir := filepath.Join(testDir, t.Name())
	err := os.MkdirAll(appDir, 0755)
	require.NoError(t, err)
	err = os.Chdir(appDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(appDir, true)
	require.NoError(t, err)
	app.WebserverType = nodeps.WebserverNginxFPM
	app.DisableSettingsManagement = true

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(packageDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	const marker = "app-level 404 with a body"
	for _, tc := range []struct {
		appType string
		docroot string
	}{
		{nodeps.AppTypePHP, ""},
		{nodeps.AppTypeMagento, ""},
		{nodeps.AppTypeMagento2, "pub"},
		{nodeps.AppTypeMaho, ""},
	} {
		docrootDir := filepath.Join(appDir, tc.docroot)
		err = os.MkdirAll(docrootDir, 0755)
		require.NoError(t, err)
		err = os.WriteFile(filepath.Join(docrootDir, "index.php"), []byte("<?php\nhttp_response_code(404);\necho '"+marker+"';\n"), 0644)
		require.NoError(t, err)

		app.Type = tc.appType
		app.Docroot = tc.docroot
		err = app.WriteConfig()
		require.NoError(t, err)

		testcommon.ClearDockerEnv()
		startErr := app.Start()
		if startErr != nil {
			appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, startErr)
			assert.NoError(getLogsErr)
			t.Fatalf("app.Start() failure for Type=%s: err=%v, health:\n%s\n\nlogs:\n=====\n%s\n=====\n", tc.appType, startErr, health, appLogs)
		}

		// The route does not exist on disk, so the front controller answers it.
		out, resp, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/route-handled-by-the-app", testcommon.WithExpectStatus(http.StatusNotFound))
		require.NoError(t, err)
		require.Contains(t, out, marker, "for Type=%s expected the app's own 404 body to pass through, got: %s", tc.appType, out)
		require.Empty(t, resp.Header.Get("X-Ddev-404-Source"), "for Type=%s expected no X-Ddev-404-Source header on an app-generated 404", tc.appType)

		err = app.Stop(true, false)
		require.NoError(t, err)
	}
}

// TestModxFriendlyURLs checks that the modx nginx template passes the request
// path to index.php as ?q=, as MODX's .htaccess does on Apache
// (RewriteRule ^(.*)$ index.php?q=$1 [L,QSA]). MODX resolves the resource from
// q, so without it every friendly URL renders the site start page. The test
// site's DynamicURI only requests /, which cannot catch that.
func TestModxFriendlyURLs(t *testing.T) {
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)
	packageDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	appDir := filepath.Join(testDir, t.Name())
	err := os.MkdirAll(appDir, 0755)
	require.NoError(t, err)
	err = os.Chdir(appDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(appDir, true)
	require.NoError(t, err)
	app.Type = nodeps.AppTypeMODX
	app.WebserverType = nodeps.WebserverNginxFPM
	app.DisableSettingsManagement = true

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(packageDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	err = os.WriteFile(filepath.Join(appDir, "index.php"), []byte("<?php\necho 'q=' . ($_GET['q'] ?? '') . ' page=' . ($_GET['page'] ?? '');\n"), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(appDir, "existing.txt"), []byte("served from disk"), 0644)
	require.NoError(t, err)
	err = app.WriteConfig()
	require.NoError(t, err)

	testcommon.ClearDockerEnv()
	startErr := app.Start()
	if startErr != nil {
		appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, startErr)
		assert.NoError(getLogsErr)
		t.Fatalf("app.Start() failure: err=%v, health:\n%s\n\nlogs:\n=====\n%s\n=====\n", startErr, health, appLogs)
	}

	baseURL := app.GetWebContainerDirectHTTPURL()
	// The path goes to MODX as q, and the original query string is kept (QSA).
	testcommon.RequireLocalHTTPContent(t, baseURL+"/news/first-article.html", "q=news/first-article.html page=")
	testcommon.RequireLocalHTTPContent(t, baseURL+"/news/?page=2", "q=news/ page=2")
	// Real files are still served directly.
	testcommon.RequireLocalHTTPContent(t, baseURL+"/existing.txt", "served from disk")
}

// TestWebserverPathInfo checks that PATH_INFO reaches PHP for a URL carrying a
// path after the script name, such as /pathinfo.php/one/two. nginx only sends it
// when the PHP location regex admits the URL and fastcgi_param PATH_INFO is set;
// apache derives it on its own. SimpleSAMLphp and WordPress PATHINFO permalinks
// are the usual consumers. See ddev/ddev#3854 and ddev/ddev#4001.
func TestWebserverPathInfo(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	assert := asrt.New(t)
	packageDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	appDir := filepath.Join(testDir, t.Name())
	err := os.MkdirAll(appDir, 0755)
	require.NoError(t, err)
	err = os.Chdir(appDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(appDir, true)
	require.NoError(t, err)
	app.Type = nodeps.AppTypePHP

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(packageDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	err = os.WriteFile(filepath.Join(appDir, "pathinfo.php"),
		[]byte(`<?php echo "PATH_INFO=[" . ($_SERVER["PATH_INFO"] ?? "") . "]";`), 0644)
	require.NoError(t, err)

	for _, webserverType := range []string{nodeps.WebserverNginxFPM, nodeps.WebserverApacheFPM} {
		app.WebserverType = webserverType
		err = app.WriteConfig()
		require.NoError(t, err)

		testcommon.ClearDockerEnv()
		startErr := app.Start()
		if startErr != nil {
			appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, startErr)
			assert.NoError(getLogsErr)
			t.Fatalf("app.Start() failure for WebserverType=%s: err=%v, health:\n%s\n\nlogs:\n=====\n%s\n=====\n", webserverType, startErr, health, appLogs)
		}

		out, _, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/pathinfo.php/one/two")
		require.NoError(t, err)
		require.Contains(t, out, "PATH_INFO=[/one/two]", "for WebserverType=%s PATH_INFO must carry the path following the script name", webserverType)

		plain, _, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/pathinfo.php")
		require.NoError(t, err)
		require.Contains(t, plain, "PATH_INFO=[]", "for WebserverType=%s a request with no path info must not invent one", webserverType)

		err = app.Stop(true, false)
		require.NoError(t, err)
	}
}

// TestWebserverNoPharWalkback checks that a file sitting on the path of a .php
// request is not executed. cgi.fix_pathinfo=1 makes PHP walk back up the path when
// SCRIPT_FILENAME does not exist, so /uploads/x.phar/y.php would run x.phar, and
// php-fpm's security.limit_extensions does not stop it because its default
// allowlist is ".php .phar". The `-f` guard in the nginx PHP block rejects the
// request before php-fpm sees it.
//
// Only nginx is checked: Debian's php-fpm Apache conf hands any .phar to php-fpm
// by filename, so Apache runs one directly whatever the path info does. A Drupal
// type is used because its PHP block also serves /update.php path-info URLs, so a
// `try_files $uri` check is not available there and the guard is the only defense.
func TestWebserverNoPharWalkback(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	assert := asrt.New(t)
	packageDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	appDir := filepath.Join(testDir, t.Name())
	err := os.MkdirAll(filepath.Join(appDir, "uploads"), 0755)
	require.NoError(t, err)
	err = os.Chdir(appDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(appDir, true)
	require.NoError(t, err)
	app.Type = nodeps.AppTypeDrupal11
	app.WebserverType = nodeps.WebserverNginxFPM

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(packageDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	err = os.WriteFile(filepath.Join(appDir, "uploads", "uploaded.phar"),
		[]byte(`<?php echo "phar-was-executed";`), 0644)
	require.NoError(t, err)

	err = app.WriteConfig()
	require.NoError(t, err)
	testcommon.ClearDockerEnv()
	startErr := app.Start()
	if startErr != nil {
		appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, startErr)
		assert.NoError(getLogsErr)
		t.Fatalf("app.Start() failure: err=%v, health:\n%s\n\nlogs:\n=====\n%s\n=====\n", startErr, health, appLogs)
	}

	walkback, _, err := testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/uploads/uploaded.phar/nonexistent.php", testcommon.WithExpectStatus(http.StatusNotFound))
	require.NoError(t, err)
	require.NotContains(t, walkback, "phar-was-executed", "a file on the path of a .php request must not be executed")
}

// TestWebserverPhpstatusUnderMutagen checks /phpstatus (aliased to
// /var/www/phpstatus.php, outside the docroot) on both webservers under Mutagen,
// whose nocopy volume at /var/www shadows that file. On apache the
// `-f %{REQUEST_FILENAME}` guard would then block the proxy to php-fpm, which is
// why apache-site.conf gives /phpstatus its own unconditional proxy handler.
func TestWebserverPhpstatusUnderMutagen(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if nodeps.IsWindows() {
		t.Skip("Skipping TestWebserverPhpstatusUnderMutagen on Windows, Mutagen setup takes too long")
	}
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)
	packageDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	appDir := filepath.Join(testDir, t.Name())
	err := os.MkdirAll(appDir, 0755)
	require.NoError(t, err)
	err = os.Chdir(appDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(appDir, true)
	require.NoError(t, err)
	app.Type = nodeps.AppTypePHP
	app.PerformanceMode = types.PerformanceModeMutagen

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(packageDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	for _, webserverType := range []string{nodeps.WebserverNginxFPM, nodeps.WebserverApacheFPM} {
		app.WebserverType = webserverType
		err = app.WriteConfig()
		require.NoError(t, err)

		testcommon.ClearDockerEnv()
		startErr := app.Start()
		if startErr != nil {
			appLogs, health, getLogsErr := ddevapp.GetErrLogsFromApp(app, startErr)
			assert.NoError(getLogsErr)
			t.Fatalf("app.Start() failure for WebserverType=%s: err=%v, health:\n%s\n\nlogs:\n=====\n%s\n=====\n", webserverType, startErr, health, appLogs)
		}

		out, stderr, err := app.Exec(&ddevapp.ExecOpts{
			Cmd: "curl -sS --fail 127.0.0.1/phpstatus",
		})
		require.NoError(t, err, "for WebserverType=%s expected /phpstatus to succeed under Mutagen, stdout=%s, stderr=%s", webserverType, out, stderr)
		require.Regexp(t, "idle processes|php is working", out, "for WebserverType=%s expected /phpstatus content", webserverType)

		// Only the in-container healthcheck may reach php-fpm through /phpstatus.
		out, _, err = testcommon.GetLocalHTTPResponse(t, app.GetWebContainerDirectHTTPURL()+"/phpstatus", testcommon.WithExpectStatus(403))
		require.NoError(t, err, "for WebserverType=%s expected /phpstatus to be forbidden from outside the container, got body:\n%s", webserverType, out)

		out, stderr, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: `curl -s -o /dev/null -w '%{http_code}' "http://$(hostname -i | cut -d' ' -f1)/phpstatus"`,
		})
		require.NoError(t, err, "stdout=%s, stderr=%s", out, stderr)
		require.Equal(t, "403", out, "for WebserverType=%s expected /phpstatus to be forbidden from the container's own IP", webserverType)

		err = app.Stop(true, false)
		require.NoError(t, err)
	}
}

// TestInternalAndExternalAccessToURL checks we can access content
// from host and from inside container by URL (with port)
// Related test: TestNetworkAliases
func TestInternalAndExternalAccessToURL(t *testing.T) {
	if nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") && nodeps.IsAppleSilicon() {
		t.Skip("Skipping on mac Apple Silicon/Lima/Colima/Rancher to ignore problems with 'connection reset by peer'")
	}

	assert := asrt.New(t)

	runTime := util.TimeTrackC(t.Name())

	site := TestSites[0]
	app := new(ddevapp.DdevApp)

	err := app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		// Set the ports back to the default was so we don't break any following tests.
		app.RouterHTTPSPort = ""
		app.RouterHTTPPort = ""
		app.AdditionalFQDNs = []string{}
		app.AdditionalHostnames = []string{}

		err = app.WriteConfig()
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
	})

	// Load files if provided
	if site.FilesTarballURL != "" {
		_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
		require.NoError(t, err)
		err = app.ImportFiles("", tarballPath, "")
		assert.NoError(err)
	}

	// Add some additional hostnames
	app.AdditionalHostnames = []string{"sub1", "sub2", "sub3"}
	app.AdditionalFQDNs = []string{"junker99.example.com"}

	// Probe used to verify that the HTTP_HOST seen by PHP retains the
	// nonstandard router port; the port has been lost in the past when
	// Debian's nginx-common overrode HTTP_HOST with the port-stripped
	// $host in /etc/nginx/fastcgi_params (Debian bug #1126960).
	hostProbe := filepath.Join(app.AppRoot, app.Docroot, "hosttest-probe.php")
	err = os.WriteFile(hostProbe, []byte(`<?php echo "HTTP_HOST=" . ($_SERVER['HTTP_HOST'] ?? '(unset)');`), 0644)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.Remove(hostProbe)
	})

	for _, pair := range []testcommon.PortPair{{HTTPPort: "8000", HTTPSPort: "8143"}, {HTTPPort: "8080", HTTPSPort: "8443"}} {
		testcommon.ClearDockerEnv()
		app.RouterHTTPPort = pair.HTTPPort
		app.RouterHTTPSPort = pair.HTTPSPort
		err = app.WriteConfig()
		assert.NoError(err)

		// Make sure that project is absolutely not running
		err = app.Stop(true, false)
		assert.NoError(err)

		err = app.StartAndWait(5)
		assert.NoError(err)

		expectedNumUrls := len(app.GetHostnames())*2 + 2
		httpURLs, _, urls := app.GetAllURLs()

		// If no https/mkcert, number of hostnames is different
		if globalconfig.GetCAROOT() == "" {
			urls = httpURLs
			expectedNumUrls = len(app.GetHostnames()) + 1
		}

		// Convert URLs to map[string]bool
		urlMap := make(map[string]bool)
		for _, u := range urls {
			urlMap[u] = true
		}

		assert.Equal(len(urlMap), expectedNumUrls, "Unexpected number of URLs returned: %d", len(urlMap))

		httpURLs, _, urls = app.GetAllURLs()
		if globalconfig.GetCAROOT() == "" {
			urls = httpURLs
		}
		urls = append(urls, "http://localhost", "http://localhost")
		for _, item := range urls {
			// Make sure internal (web container) access is successful
			parts, err := url.Parse(item)
			require.NoError(t, err, "url.Parse of item=%v failed", item)
			require.NotNil(t, parts, "url.Parse of item=%v failed", item)
			// Only try it if not an IP address URL; those won't be right
			hostParts := strings.Split(parts.Host, ".")

			// Make sure access from host is successful
			// But "localhost" is only for inside container.
			if parts.Host != "localhost" {
				// Retry to ride out the occasional M1 EOF on the first hit.
				testcommon.AssertLocalHTTPContent(t, item+site.Safe200URIWithExpectation.URI, site.Safe200URIWithExpectation.Expect,
					testcommon.WithMessagef("each external URL should be reachable from the host with expected content"),
					testcommon.WithMaxAttempts(2),
				)
				// PHP must see the full Host header including the nonstandard
				// router port, or apps will build absolute URLs without it.
				testcommon.AssertLocalHTTPContent(t, item+"/hosttest-probe.php", "HTTP_HOST="+parts.Host,
					testcommon.WithMessagef("HTTP_HOST seen by PHP should retain the nonstandard port for %s", item),
					testcommon.WithMaxAttempts(2),
				)
			}

			if _, err := strconv.ParseInt(hostParts[0], 10, 64); err != nil {
				out, _, err := app.Exec(&ddevapp.ExecOpts{
					Service: "web",
					Cmd:     "curl -sS --fail " + item + site.Safe200URIWithExpectation.URI,
				})
				assert.NoError(err, "failed curl to %s: %v", item+site.Safe200URIWithExpectation.URI, err)
				assert.Contains(out, site.Safe200URIWithExpectation.Expect)
			}
		}
	}

	out, err := exec.RunHostCommand(DdevBin, "list")
	assert.NoError(err)
	t.Logf("\n=========== output of ddev list ==========\n%s\n============\n", out)
	out, err = exec.RunHostCommand("docker", "logs", "ddev-router")
	assert.NoError(err)
	t.Logf("\n=========== output of docker logs ddev-router ==========\n%s\n============\n", out)

	runTime()
}

// TestCaptureLogs checks that app.CaptureLogs() works
func TestCaptureLogs(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	site := TestSites[0]
	defer util.TimeTrackC(fmt.Sprintf("%s CaptureLogs", site.Name))()

	app := ddevapp.DdevApp{}

	err := app.Init(site.Dir)
	assert.NoError(err)
	err = app.Start()
	assert.NoError(err)

	logs, err := app.CaptureLogs("web", false, "100")
	assert.NoError(err)

	assert.Contains(logs, "INFO spawned")

	err = app.Stop(true, false)
	assert.NoError(err)
}

// TestHostDBPort tests to make sure that the host_db_port specification has the intended effect
func TestHostDBPort(t *testing.T) {
	if dockerutil.IsColima() || dockerutil.IsLima() || dockerutil.IsRancherDesktop() {
		t.Skip("Skipping test on Lima/Colima/Rancher because of constant port problems")
	}
	assert := asrt.New(t)
	defer util.TimeTrackC(t.Name())()
	origDir, _ := os.Getwd()

	site := TestSites[0]
	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(site.Dir, false)
	assert.NoError(err)

	showportPath := app.GetConfigPath("commands/host/showport")
	err = os.MkdirAll(filepath.Dir(showportPath), 0755)
	assert.NoError(err)
	err = fileutil.CopyFile(filepath.Join(origDir, "testdata", t.Name(), "showport"), showportPath)
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		app.HostDBPort = ""
		app.Database.Type = nodeps.MariaDB
		app.Database.Version = nodeps.MariaDBDefaultVersion
		err = app.WriteConfig()
		assert.NoError(err)
		_ = os.RemoveAll(showportPath)
	})
	clientTool := ""

	// Make sure that everything works with and without
	// an explicitly specified hostDBPort
	for _, dbType := range []string{nodeps.MariaDB, nodeps.Postgres} {
		switch dbType {
		case nodeps.MariaDB:
			clientTool = app.GetDBClientCommand()
			app.Database = ddevapp.DatabaseDesc{Type: dbType, Version: nodeps.MariaDBDefaultVersion}
		case nodeps.Postgres:
			clientTool = "psql"
			app.Database = ddevapp.DatabaseDesc{Type: dbType, Version: nodeps.PostgresDefaultVersion}
		}

		for _, hostDBPort := range []string{"", "19998"} {
			app.HostDBPort = hostDBPort
			err = app.Stop(true, false)
			require.NoError(t, err)
			err = app.WriteConfig()
			require.NoError(t, err)
			err = app.Start()
			require.NoError(t, err)

			desc, err := app.Describe(false)
			assert.NoError(err)

			dockerIP, err := dockerutil.GetDockerIP()
			assert.NoError(err)
			dbinfo := desc["dbinfo"].(map[string]any)
			dbPort := dbinfo["published_port"].(int)
			dbPortStr := strconv.Itoa(dbPort)

			if app.HostDBPort != "" {
				assert.EqualValues(app.HostDBPort, dbPortStr)
			}

			if !util.IsCommandAvailable(clientTool) {
				t.Logf("Skipping %s check because %s tool not available", clientTool, clientTool)
			} else {
				// Running MySQL or psql against the container ensures that we can get there via the values
				// in ddev describe
				c := fmt.Sprintf(`export MYSQL_PWD=db; %s -N --user=db --host=%s --port=%d --database=db -e 'SELECT 1;'`, app.GetDBClientCommand(), dockerIP, dbPort)
				if dbType == nodeps.Postgres {
					c = fmt.Sprintf("export PGPASSWORD=db; psql -U db -t --host=%s --port=%d --dbname=db -c 'SELECT 1;'", dockerIP, dbPort)
				}

				out, err := exec.RunHostCommand("bash", "-c", c)
				assert.NoError(err, "Failed to run%v: err=%v, out=%v", c, err, out)
				out = strings.ReplaceAll(out, "\r", "")
				out = strings.ReplaceAll(out, " ", "")
				lines := strings.Split(out, "\n")
				// Newer mariadb clients may emit an unrelated stderr warning
				// (e.g. about --ssl-verify-server-cert with a passwordless
				// login) that gets mixed into CombinedOutput, so check for the
				// SELECT result on any line rather than locking to lines[0].
				assert.Contains(lines, "1", "expected '1' in output, got: %v", lines)
			}

			// Running the test host custom command "showport" ensures that the DDEV_HOST_DB_PORT
			// is getting in there available to host custom commands.
			_, _ = exec.RunHostCommand(DdevBin, "utility", "fix-commands")
			out, err := exec.RunHostCommand(DdevBin, "showport")
			assert.NoError(err)
			assert.Contains(out, "DDEV_HOST_DB_PORT="+dbPortStr, "dbType=%s, out=%s, err=%v", dbType, out, err)
		}
	}
}

// TestPortSpecifications tests to make sure that one project can't step on the
// ports used by another
func TestPortSpecifications(t *testing.T) {
	if nodeps.IsWSL2() {
		t.Skip("Skipping on WSL2 because of inconsistent Docker behavior acquiring ports")
	}
	assert := asrt.New(t)
	defer util.TimeTrackC("TestPortSpecifications")()
	testDir, _ := os.Getwd()

	site0 := TestSites[0]
	switchDir := site0.Chdir()
	defer switchDir()

	nospecApp := ddevapp.DdevApp{}
	err := nospecApp.Init(site0.Dir)
	assert.NoError(err)
	err = nospecApp.WriteConfig()
	require.NoError(t, err)
	err = globalconfig.ReadGlobalConfig()
	require.NoError(t, err)
	// Since host ports were not explicitly set in nospecApp, they shouldn't be in globalconfig.
	require.Empty(t, globalconfig.DdevProjectList[nospecApp.Name].UsedHostPorts)

	err = nospecApp.Start()
	assert.NoError(err)

	// Now that we have a working nospecApp with engine-assigned host ports, test that we
	// can't use those ports while nospecApp is running

	_ = os.Chdir(testDir)
	ddevDir, _ := filepath.Abs("./testdata/TestPortSpecifications/.ddev")

	specAppPath := testcommon.CreateTmpDir(t.Name() + "_specapp")

	err = fileutil.CopyDir(ddevDir, filepath.Join(specAppPath, ".ddev"))
	require.NoError(t, err, "could not copy to specAppPath %v", specAppPath)

	specAPP, err := ddevapp.NewApp(specAppPath, false)
	assert.NoError(err)

	t.Cleanup(func() {
		_ = specAPP.Stop(true, false)
		_ = os.RemoveAll(specAppPath)
	})

	// It should be able to WriteConfig and Start with the configured host ports it came up with
	err = specAPP.WriteConfig()
	assert.NoError(err)
	err = specAPP.Start()
	assert.NoError(err)
	//nolint: errcheck
	err = specAPP.Stop(false, false)
	require.NoError(t, err)
	// Verify that DdevGlobalConfig got updated properly
	require.NotEmpty(t, globalconfig.DdevProjectList[specAPP.Name])
	require.NotEmpty(t, globalconfig.DdevProjectList[specAPP.Name].UsedHostPorts)

	// However, if we change change the name to make it appear to be a
	// different project, we should not be able to config or start
	conflictApp, err := ddevapp.NewApp(specAppPath, false)
	assert.NoError(err)
	conflictApp.Name = "conflictapp"

	t.Cleanup(func() {
		err = conflictApp.Stop(true, false)
		assert.NoError(err)
	})
	err = conflictApp.WriteConfig()
	assert.Error(err)
	err = conflictApp.Start()
	assert.Error(err, "Expected error starting conflictApp=%v", conflictApp)

	// Now delete the specAPP and we should be able to use the conflictApp
	err = specAPP.Stop(true, false)
	assert.NoError(err)
	assert.Empty(globalconfig.DdevProjectList[specAPP.Name])

	err = conflictApp.WriteConfig()
	assert.NoError(err)
	err = conflictApp.Start()
	assert.NoError(err)

	require.NotEmpty(t, globalconfig.DdevProjectList[conflictApp.Name])
	require.NotEmpty(t, globalconfig.DdevProjectList[conflictApp.Name].UsedHostPorts)
}

// TestGetProjects exercises GetProjects()
// It's only here for profiling at this point
func TestGetProjects(t *testing.T) {
	assert := asrt.New(t)
	defer util.TimeTrackC(t.Name())()

	apps, err := ddevapp.GetProjects(false)
	assert.NoError(err)
	_ = apps
}

// TestGetProjectsMissingApp exercises GetProjects() with a missing project from filesystem
func TestGetProjectsMissingApp(t *testing.T) {
	tmpDir := testcommon.CreateTmpDir(t.Name())
	badApp, err := ddevapp.NewApp(tmpDir, false)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = badApp.Stop(true, false)
		_ = os.RemoveAll(tmpDir)
	})

	err = badApp.WriteConfig()
	require.NoError(t, err)
	// This would normally have been done early in root.go's init()
	// but we can do it early here. sshfs is pretty slow
	// so colima with sshfs or rancher desktop with sshfs might fail
	// on /mnt/ddev_config
	err = ddevapp.PopulateExamplesCommandsHomeadditions(badApp.Name)
	require.NoError(t, err)

	err = badApp.Start()
	require.NoError(t, err)
	// Make sure the new badApp is listed
	l, err := ddevapp.GetProjects(false)
	require.NoError(t, err)
	m := ddevapp.AppSliceToMap(l)
	require.NotEmptyf(t, m[badApp.Name], "app not found when it should be")
	// Remove the badApp from the filesystem and verify
	// that it is no longer listed
	err = badApp.Stop(false, false)
	require.NoError(t, err)
	_ = os.RemoveAll(badApp.AppRoot)
	l, err = ddevapp.GetProjects(false)
	require.NoError(t, err)
	m = ddevapp.AppSliceToMap(l)
	require.Emptyf(t, m[badApp.Name], "map should no longer have badapp")
}

// TestCustomCerts makes sure that added custom certificates are respected and used
func TestCustomCerts(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if globalconfig.GetCAROOT() == "" {
		t.Skip("can't test custom certs without https enabled, skipping")
	}
	assert := asrt.New(t)

	origDir, _ := os.Getwd()
	site := TestSites[0]
	_ = os.Chdir(site.Dir)

	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)

	certDir := app.GetConfigPath("custom_certs")
	err = os.MkdirAll(certDir, 0755)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = os.RemoveAll(certDir)
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: fmt.Sprintf("rm -f /mnt/ddev-global-cache/custom_certs/%s*", app.GetHostname()),
		})
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.Chdir(origDir)
	})

	// Start with PowerOff to have clean router, otherwise router is already live with unknown content
	ddevapp.PowerOff()

	// Start without cert and make sure normal DNS names are there
	err = app.Start()
	require.NoError(t, err)
	c := fmt.Sprintf("openssl s_client -connect %s:%s -servername %s </dev/null 2>/dev/null | openssl x509 -noout -text | perl -l -0777 -ne '@names=/\\bDNS:([^\\s,]+)/g; print join(\"\\n\", sort @names);'", app.GetHostname(), app.GetPrimaryRouterHTTPSPort(), app.GetHostname())
	stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Cmd: c,
	})
	require.NoError(t, err, "failed to run openssl command '%s' against router, stdout='%s', stderr='%s'", c, stdout, stderr)
	stdout = strings.Trim(stdout, "\r\n")
	// The per-project cert now carries only this project's own hostnames; the
	// shared *.ddev.site wildcard moved to the default cert.
	// See https://github.com/ddev/ddev/issues/8562
	require.Contains(t, stdout, app.GetHostname(), "per-project cert should contain the project hostname, stdout='%s'", stdout)
	require.NotContains(t, stdout, "*.ddev.site", "per-project cert should no longer carry the shared *.ddev.site wildcard, stdout='%s'", stdout)

	// Now stop it so we can install new custom cert.
	err = app.Stop(true, false)
	require.NoError(t, err)

	// Generate a cert/key in .ddev/custom_certs carrying the project hostname
	// plus a marker SAN a ddev-generated cert would never have, so we can prove
	// the custom cert (not the generated one) is served.
	// mkcert --cert-file d9composer.ddev.site.crt --key-file d9composer.ddev.site.key d9composer.ddev.site
	// For Traefik generation, it's app.Name,
	// mkcert --cert-file d9.crt --key-file d9.key d9.ddev.site
	baseCertName := app.Name
	customCertMarker := "custom-cert-marker.example.com"

	stdout, err = exec.RunHostCommand("mkcert", "--cert-file", filepath.Join(certDir, baseCertName+".crt"), "--key-file", filepath.Join(certDir, baseCertName+".key"), app.GetHostname(), customCertMarker)
	require.NoError(t, err, "mkcert command failed, stdout=%s", stdout)

	err = app.Start()
	require.NoError(t, err)
	_ = app.MutagenSyncFlush()

	stdout, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: fmt.Sprintf("set -eu -o pipefail; openssl s_client -connect %s:%s -servername %s </dev/null 2>/dev/null | openssl x509 -noout -text | perl -l -0777 -ne '@names=/\\bDNS:([^\\s,]+)/g; print join(\"\\n\", sort @names);'", app.GetHostname(), app.GetPrimaryRouterHTTPSPort(), app.GetHostname()),
	})
	require.NoError(t, err, "openssl command failed, stdout='%s', stderr='%s'", stdout, stderr)
	stdout = strings.Trim(stdout, "\r\n")
	// The served cert must be the custom one: it has the marker SAN and lacks
	// the shared *.ddev.site wildcard.
	require.Contains(t, stdout, customCertMarker, "served cert should be the custom cert containing the marker SAN, stdout='%s', stderr='%s'", stdout, stderr)
	require.Contains(t, stdout, app.GetHostname(), "served custom cert should contain the project hostname, stdout='%s', stderr='%s'", stdout, stderr)
	require.NotContains(t, stdout, "*.ddev.site", "custom cert should not contain the shared *.ddev.site wildcard, stdout='%s', stderr='%s'", stdout, stderr)
}

// TestEnvironmentVariables tests to make sure that documented environment variables appear
// in the web container and on the host.
func TestEnvironmentVariables(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()
	t.Setenv("DDEV_DEBUG", "")
	customCmd := filepath.Join(origDir, "testdata", t.Name(), "showhostenvvar")
	site := TestSites[0]

	app, err := ddevapp.NewApp(site.Dir, false)
	assert.NoError(err)
	err = os.Chdir(site.Dir)
	assert.NoError(err)
	customCmdDest := app.GetConfigPath("commands/host/" + "showhostenvvar")

	err = os.MkdirAll(filepath.Dir(customCmdDest), 0755)
	require.NoError(t, err)
	err = fileutil.CopyFile(customCmd, customCmdDest)
	require.NoError(t, err)

	dbFamily := "mysql"
	if app.Database.Type == "postgres" {
		// 'postgres' & 'postgresql' are both valid, but we'll go with the shorter one.
		dbFamily = "postgres"
	}

	t.Cleanup(func() {
		err = os.RemoveAll(customCmdDest)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})

	err = app.Restart()
	require.NoError(t, err)

	primaryURL := app.GetPrimaryURL()
	scheme, primaryURLWithoutPort, primaryURLPort := nodeps.ParseURL(primaryURL)
	uidStr, gidStr, username := dockerutil.GetContainerUser()

	// This set of webContainerExpectations should be maintained to match the list in the docs
	webContainerExpectations := map[string]string{
		"DDEV_APPROOT":                  "/var/www/html",
		"DDEV_DATABASE":                 app.Database.Type + ":" + app.Database.Version,
		"DDEV_DATABASE_FAMILY":          dbFamily,
		"DDEV_DOCROOT":                  app.GetDocroot(),
		"DDEV_FILES_DIR":                app.GetContainerUploadDir(),
		"DDEV_FILES_DIRS":               strings.Join(app.GetContainerUploadDirs(), ","),
		"DDEV_GID":                      gidStr,
		"DDEV_HOSTNAME":                 app.GetHostname(),
		"DDEV_MUTAGEN_ENABLED":          strconv.FormatBool(app.IsMutagenEnabled()),
		"DDEV_PHP_VERSION":              app.PHPVersion,
		"DDEV_PRIMARY_URL":              primaryURL,
		"DDEV_PRIMARY_URL_PORT":         primaryURLPort,
		"DDEV_PRIMARY_URL_WITHOUT_PORT": primaryURLWithoutPort,
		"DDEV_PROJECT":                  app.Name,
		"DDEV_PROJECT_TYPE":             app.Type,
		"DDEV_ROUTER_HTTP_PORT":         app.GetPrimaryRouterHTTPPort(),
		"DDEV_ROUTER_HTTPS_PORT":        app.GetPrimaryRouterHTTPSPort(),
		"DDEV_SCHEME":                   scheme,
		"DDEV_SITENAME":                 app.Name,
		"DDEV_TLD":                      app.ProjectTLD,
		"DDEV_UID":                      uidStr,
		"DDEV_USER":                     username,
		"DDEV_VERSION":                  versionconstants.DdevVersion,
		"DDEV_WEBSERVER_TYPE":           app.WebserverType,
		"IS_DDEV_PROJECT":               "true",
	}

	_ = app.DockerEnv()
	for k, v := range webContainerExpectations {
		envVal, _, err := app.Exec(&ddevapp.ExecOpts{
			Cmd: fmt.Sprintf("echo ${%s}", k),
		})
		assert.NoError(err)
		envVal = strings.Trim(envVal, "\r\n")
		assert.Equal(v, envVal)
	}

	dbPort, err := app.GetPublishedPort("db")
	dbPortStr := strconv.Itoa(dbPort)
	if dbPortStr == "-1" || err != nil {
		dbPortStr = ""
	}
	if app.HostDBPort != "" {
		dbPortStr = app.HostDBPort
	}

	httpPort, err := app.GetPublishedPort("web")
	require.NoError(t, err)
	httpsPort, err := app.GetPublishedPortForPrivatePort("web", 443)
	require.NoError(t, err)

	// This set of hostExpectations should be maintained in parallel with documentation
	hostExpectations := map[string]string{
		"DDEV_APPROOT":                  app.AppRoot,
		"DDEV_DATABASE":                 app.Database.Type + ":" + app.Database.Version,
		"DDEV_DATABASE_FAMILY":          dbFamily,
		"DDEV_DOCROOT":                  app.GetDocroot(),
		"DDEV_GID":                      gidStr,
		"DDEV_GOARCH":                   runtime.GOARCH,
		"DDEV_GOOS":                     runtime.GOOS,
		"DDEV_HOSTNAME":                 app.GetHostname(),
		"DDEV_HOST_DB_PORT":             dbPortStr,
		"DDEV_HOST_HTTP_PORT":           strconv.Itoa(httpPort),
		"DDEV_HOST_HTTPS_PORT":          strconv.Itoa(httpsPort),
		"DDEV_HOST_MAILPIT_PORT":        app.HostMailpitPort,
		"DDEV_HOST_WEBSERVER_PORT":      strconv.Itoa(httpPort),
		"DDEV_MAILPIT_HTTP_PORT":        app.GetMailpitHTTPPort(),
		"DDEV_MAILPIT_HTTPS_PORT":       app.GetMailpitHTTPSPort(),
		"DDEV_MUTAGEN_ENABLED":          strconv.FormatBool(app.IsMutagenEnabled()),
		"DDEV_PHP_VERSION":              app.PHPVersion,
		"DDEV_PRIMARY_URL":              primaryURL,
		"DDEV_PRIMARY_URL_PORT":         primaryURLPort,
		"DDEV_PRIMARY_URL_WITHOUT_PORT": primaryURLWithoutPort,
		"DDEV_PROJECT":                  app.Name,
		"DDEV_PROJECT_TYPE":             app.Type,
		"DDEV_ROUTER_HTTP_PORT":         app.GetPrimaryRouterHTTPPort(),
		"DDEV_ROUTER_HTTPS_PORT":        app.GetPrimaryRouterHTTPSPort(),
		"DDEV_SCHEME":                   scheme,
		"DDEV_SITENAME":                 app.Name,
		"DDEV_TLD":                      app.ProjectTLD,
		"DDEV_UID":                      uidStr,
		"DDEV_USER":                     username,
		"DDEV_WEBSERVER_TYPE":           app.WebserverType,
	}

	for k, v := range hostExpectations {
		envVal, err := exec.RunHostCommand(DdevBin, "showhostenvvar", k)
		assert.NoError(err, "could not run %s %s %s, result=%s", DdevBin, "showhostenvvar", k, envVal)
		envVal = strings.Trim(envVal, "\r\n")
		lines := strings.Split(envVal, "\n")
		assert.Equal(v, lines[0], "expected envvar $%s to equal '%s', but it was '%s'", k, v, envVal)
	}
}

// TestNoColorInsideContainers ensures that the NO_COLOR environment variable,
// when set on the host, is propagated into the container environment.
func TestNoColorInsideContainers(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	t.Setenv("NO_COLOR", "1")

	origDir, _ := os.Getwd()
	site := TestSites[0]

	app, err := ddevapp.NewApp(site.Dir, false)
	assert.NoError(err)

	err = os.Chdir(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.Chdir(origDir)
	})

	err = app.Start()
	require.NoError(t, err)

	out, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     `printenv NO_COLOR`,
	})
	assert.NoError(err)
	assert.Equal("1", strings.TrimSpace(out))

	out, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     `printenv NO_COLOR`,
	})
	assert.NoError(err)
	assert.Equal("1", strings.TrimSpace(out))
}

// TestEnvFile tests checks behavior of .ddev/.env files
func TestEnvFile(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	origDir, _ := os.Getwd()
	site := TestSites[0]

	// So the global .env files written below can't clobber the ones you have
	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)
	t.Cleanup(func() {
		testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)
	})

	app, err := ddevapp.NewApp(site.Dir, false)
	assert.NoError(err)
	err = os.Chdir(site.Dir)
	assert.NoError(err)

	globalDir := globalconfig.GetGlobalDdevDir()

	err = fileutil.TemplateStringToFile("JUNK1=junk1\nJUNK2=junk2\nSHARED=project\n", nil, app.GetConfigPath(".env"))
	require.NoError(t, err)
	err = fileutil.TemplateStringToFile("DBONLY=dbonly\n", nil, app.GetConfigPath(".env.db"))
	require.NoError(t, err)
	err = fileutil.TemplateStringToFile("SHARED=global\nGLOBALALL=globalall\n", nil, filepath.Join(globalDir, ".env"))
	require.NoError(t, err)
	err = fileutil.TemplateStringToFile("GLOBALWEB=globalweb\n", nil, filepath.Join(globalDir, ".env.web"))
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		for _, f := range []string{app.GetConfigPath(".env"), app.GetConfigPath(".env.db")} {
			err = os.RemoveAll(f)
			assert.NoError(err)
		}
		err = os.Chdir(origDir)
		assert.NoError(err)
	})

	err = app.Start()
	require.NoError(t, err)

	// This set of webContainerExpectations should be maintained to match the list in the docs
	expectedCustomEnv := map[string]map[string]string{
		"web": {
			"JUNK1":     "junk1",
			"JUNK2":     "junk2",
			"GLOBALALL": "globalall",
			"GLOBALWEB": "globalweb",
			// The project .env wins over the global .env
			"SHARED": "project",
			// .env.db belongs to another service
			"DBONLY": "unset",
		},
		"db": {
			"GLOBALALL": "globalall",
			"GLOBALWEB": "unset",
			"DBONLY":    "dbonly",
			"SHARED":    "project",
		},
	}
	for service, expectations := range expectedCustomEnv {
		for k, v := range expectations {
			envVal, stderr, err := app.Exec(&ddevapp.ExecOpts{
				Service: service,
				Cmd:     fmt.Sprintf("echo ${%s:-unset}", k),
			})
			assert.NoError(err, "unable to exec in %s container: %s", service, stderr)
			envVal = strings.Trim(envVal, "\r\n")
			assert.Equal(v, envVal, "unexpected value for %s in %s container", k, service)
		}
	}
}

// constructContainerName builds a container name given the type (web/db) and the app
func constructContainerName(containerType string, app *ddevapp.DdevApp) (string, error) {
	c, err := app.FindContainerByType(containerType)
	if err != nil {
		return "", err
	}
	if c == nil {
		return "", fmt.Errorf("no container exists for containerType=%s app=%v", containerType, app)
	}
	name := dockerutil.ContainerName(c)
	return name, nil
}

// TestStartRunningProjectWebReady checks that a start of a running project,
// which restarts supervisord in web, returns only once web serves again.
func TestStartRunningProjectWebReady(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	origDir, _ := os.Getwd()
	site := TestSites[0]
	testcommon.ClearDockerEnv()
	app, err := ddevapp.NewApp(site.Dir, true)
	require.NoError(t, err)
	origWebserverType := app.WebserverType
	origWebExtraDaemons := app.WebExtraDaemons
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		require.NoError(t, app.Stop(true, false))
		app.WebserverType = origWebserverType
		app.WebExtraDaemons = origWebExtraDaemons
		require.NoError(t, app.WriteConfig())
	})

	supervisordPIDs := func() string {
		out, _, err := app.Exec(&ddevapp.ExecOpts{Cmd: "pgrep supervisord"})
		require.NoError(t, err, out)
		return strings.TrimSpace(out)
	}
	requireServing := func(webserverType string, when string) {
		cmds := []string{"curl -sSf -o /dev/null http://127.0.0.1:8025"}
		if webserverType != nodeps.WebserverGeneric {
			cmds = append(cmds,
				"curl -sSf -o /dev/null http://127.0.0.1/phpstatus",
				"curl -sSk -o /dev/null https://127.0.0.1/",
			)
		}
		for _, cmd := range cmds {
			out, stderr, err := app.Exec(&ddevapp.ExecOpts{Cmd: cmd})
			require.NoError(t, err, "%s failed %s with webserver_type=%s: %s %s", cmd, when, webserverType, out, stderr)
		}
		out, stderr, err := app.Exec(&ddevapp.ExecOpts{Cmd: "supervisorctl status webextradaemons:sleeper"})
		require.NoError(t, err, "web_extra_daemons should run %s with webserver_type=%s: %s %s", when, webserverType, out, stderr)
		require.Contains(t, out, "RUNNING", "web_extra_daemons should run %s with webserver_type=%s", when, webserverType)
	}

	app.WebExtraDaemons = []ddevapp.WebExtraDaemon{
		{Name: "sleeper", Command: "sleep infinity", Directory: "/var/www/html"},
	}

	for _, webserverType := range []string{nodeps.WebserverNginxFPM, nodeps.WebserverApacheFPM, nodeps.WebserverGeneric} {
		app.WebserverType = webserverType
		require.NoError(t, app.WriteConfig())
		// A start that switches to generic can leave config the next start changes
		require.NoError(t, app.Stop(false, false))
		require.NoError(t, app.Start())
		// Where the engine picks host ports, the next start pins them and recreates web
		if !dockerutil.CanCheckHostPortsLocally() {
			require.NoError(t, app.Start())
		}
		oldWeb, err := dockerutil.InspectContainer(ddevapp.GetContainerName(app, "web"))
		require.NoError(t, err)
		oldPIDs := supervisordPIDs()

		require.NoError(t, app.Start())
		requireServing(webserverType, "right after a second start")
		newWeb, err := dockerutil.InspectContainer(ddevapp.GetContainerName(app, "web"))
		require.NoError(t, err)
		require.Equal(t, oldWeb.ID, newWeb.ID, "a second start should keep the web container with webserver_type=%s", webserverType)
		require.NotEqual(t, oldPIDs, supervisordPIDs(), "a second start should restart supervisord with webserver_type=%s", webserverType)

		require.NoError(t, app.Restart())
		requireServing(webserverType, "right after a restart")
	}
}
