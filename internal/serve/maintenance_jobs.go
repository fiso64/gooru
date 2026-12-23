package serve

import (
	"net/http"
	"strings"
)

type MaintenanceJobDTO struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Running     bool   `json:"running"`
	// Whether a user has canceled it, so it does not start by itself.
	Stopped bool `json:"stopped"`
}

type MaintenanceJobListResponse struct {
	Items []MaintenanceJobDTO `json:"items"`
}

type MaintenanceJobRunResponse struct {
	Job     MaintenanceJobDTO `json:"job"`
	Created bool              `json:"created"`
}

func (s *Server) handleMaintenanceJobs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
		return
	}
	items := []MaintenanceJobDTO{}
	for _, job := range s.jobs {
		if !job.on() {
			continue
		}
		_, running, err := job.client.ActiveBackgroundJob(job.Kind)
		var stopped bool
		if err == nil {
			stopped, err = job.client.BackgroundJobStopped(job.Kind)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to inspect maintenance job state", nil)
			return
		}
		items = append(items, MaintenanceJobDTO{ID: job.id, Name: job.title, Description: job.description, Running: running, Stopped: stopped})
	}
	writeJSON(w, http.StatusOK, MaintenanceJobListResponse{Items: items})
}

func (s *Server) handleMaintenanceJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
		return
	}
	job := s.jobs.byID(strings.TrimPrefix(r.URL.Path, "/api/v1/maintenance-jobs/"))
	if job == nil {
		writeError(w, http.StatusNotFound, "maintenance_job_not_found", "maintenance job not found", nil)
		return
	}
	created, err := job.start()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to enqueue maintenance job", nil)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusAccepted
	}
	writeJSON(w, status, MaintenanceJobRunResponse{Created: created, Job: MaintenanceJobDTO{
		ID: job.id, Name: job.title, Description: job.description, Running: true,
	}})
}
