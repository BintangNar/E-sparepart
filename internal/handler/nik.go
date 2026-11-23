package handler

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"sparepart-mgmt/internal/repository"
)

func LookupKaryawanByID(c *gin.Context) {
	idCard := strings.TrimSpace(c.Query("id"))
	if idCard == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "nomor karyawan kosong."})
		return
	}

	log.Printf("[ManualID] Lookup request - id=%s", idCard)

	var foundName, foundDivision string
	var found bool

	if emp, err := repository.GetEmployeeByIDCard(idCard); err == nil {
		foundName = emp.FullName
		foundDivision = emp.Division
		found = true
		log.Printf("[ManualID] Match id_card_number : %s -> %s", idCard, foundName)
	}

	if !found {
		if user, err := repository.GetUserByIDCard(idCard); err == nil {
			foundName = user.FullName
			foundDivision = user.Division
			found = true
			log.Printf("[ManualID] Match user id_card: %s → %s", idCard, foundName)
		}
	}

	if !found {
		log.Printf("[ManualID] ID tidak dikenal: %s", idCard)
		c.JSON(http.StatusNotFound, gin.H{"error": "ID Karyawan tidak ditemukan.", "id_card": idCard})
		return
	}

	c.JSON(http.StatusOK, gin.H{"name": foundName, "division": foundDivision})
}
