package torznab

import "encoding/xml"

type Caps struct {
	XMLName    xml.Name   `xml:"caps"`
	Server     Server     `xml:"server"`
	Limits     Limits     `xml:"limits"`
	Searching  Searching  `xml:"searching"`
	Categories Categories `xml:"categories"`
}

type Server struct {
	Title   string `xml:"title,attr"`
	Version string `xml:"version,attr"`
}

type Limits struct {
	Max     int `xml:"max,attr"`
	Default int `xml:"default,attr"`
}

type Searching struct {
	Search     SearchMode `xml:"search"`
	BookSearch SearchMode `xml:"book-search"`
}

type SearchMode struct {
	Available       string `xml:"available,attr"`
	SupportedParams string `xml:"supportedParams,attr"`
}

type Categories struct {
	Category []Category `xml:"category"`
}

type Category struct {
	ID          int    `xml:"id,attr"`
	Name        string `xml:"name,attr"`
	Description string `xml:"description,attr"`
}

func CapsXML(indexerName string) ([]byte, error) {
	return CapsXMLFor(indexerName, true)
}

// CapsXMLFor builds the capabilities document; audiobooks says whether the
// audiobook category is offered.
func CapsXMLFor(indexerName string, audiobooks bool) ([]byte, error) {
	if indexerName == "" {
		indexerName = "shelfbridge"
	}
	caps := Caps{
		Server: Server{Title: indexerName, Version: "0.1"},
		Limits: Limits{Max: 100, Default: 100},
		Searching: Searching{
			Search:     SearchMode{Available: "yes", SupportedParams: "q,cat,limit"},
			BookSearch: SearchMode{Available: "yes", SupportedParams: "q,title,author,cat,limit"},
		},
		Categories: Categories{
			Category: []Category{
				{ID: 7020, Name: "Books/EBook", Description: "Ebooks"},
			},
		},
	}
	if audiobooks {
		caps.Categories.Category = append(caps.Categories.Category, Category{ID: 3030, Name: "Audio/Audiobook", Description: "Audiobooks"})
	}
	out, err := xml.MarshalIndent(caps, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), out...), nil
}
